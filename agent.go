// Package agent is a stateless agent loop. The caller owns the
// conversation: every Run gets the whole history and returns only the
// messages that turn added, for the caller to store.
package agent

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
)

type Config struct {
	Model        Model
	Instructions string // required: the whole system prompt but for the tools' Guidelines
	Tools        []Tool // the only tools the model gets; none by default

	// MaxOutput is the most bytes of a tool result the model reads inline;
	// 0 means 4KB. A longer result goes to SaveOutput, and the model reads
	// where it is and its first and last lines. With no SaveOutput, the
	// model reads the whole result.
	MaxOutput  int
	SaveOutput func(ctx context.Context, call ToolCall, output string) (path string, err error)

	// OnRequest, when set, sees every request just before it goes to the
	// model, to log or inspect exactly what the model reads.
	OnRequest func(Request)
}

// Agent holds configuration only, so one Agent serves any number of
// concurrent turns.
type Agent struct {
	cfg     Config
	system  string
	specs   []ToolSpec
	tools   map[string]Tool
	schemas map[string]*inputSchema
	names   []string
}

func New(cfg Config) (*Agent, error) {
	if cfg.Model == nil {
		return nil, errors.New("agent: Config.Model is nil")
	}
	if strings.TrimSpace(cfg.Instructions) == "" {
		return nil, errors.New("agent: Config.Instructions is empty")
	}
	if cfg.MaxOutput <= 0 {
		cfg.MaxOutput = 4 << 10
	}
	a := &Agent{
		cfg:     cfg,
		system:  systemPrompt(cfg.Instructions, cfg.Tools),
		tools:   map[string]Tool{},
		schemas: map[string]*inputSchema{},
	}
	for _, t := range cfg.Tools {
		if t.Name == "" || t.Run == nil {
			return nil, fmt.Errorf("agent: tool %q needs a Name and a Run", t.Name)
		}
		if _, dup := a.tools[t.Name]; dup {
			return nil, fmt.Errorf("agent: two tools named %q", t.Name)
		}
		if len(t.Schema) > 0 {
			s, err := compileSchema(t.Name, t.Schema)
			if err != nil {
				return nil, fmt.Errorf("agent: tool %q: schema: %w", t.Name, err)
			}
			a.schemas[t.Name] = s
		}
		a.tools[t.Name] = t
		a.names = append(a.names, t.Name)
		a.specs = append(a.specs, ToolSpec{Name: t.Name, Description: t.Description, Schema: t.Schema})
	}
	return a, nil
}

// Turn is the input of one Run.
type Turn struct {
	// History is the whole conversation, ending with a user message or tool
	// results. Run does not change it. A history that ends with tool
	// results continues a turn that was paused or stopped.
	History []Message
	// Between, when set, is called before each model call, so after every
	// tool call of the step before has finished. The messages it returns
	// (a staff member's steer, as user messages) join the history there;
	// pause ends the turn with StopPaused, after adding them.
	//
	// It is called once more, with answered true, when the model has just
	// answered (or been cut short) instead of calling a tool: messages it
	// returns then go on the turn, which calls the model again, so a steer
	// that came while the model wrote is not lost. When it returns none the
	// turn ends, and the caller should take no more.
	Between func(answered bool) (add []Message, pause bool)
}

// View returns the request the turn's first model call sends. Use it to
// see, test or snapshot exactly what the model reads.
func (a *Agent) View(t Turn) Request { return a.request(t.History) }

func (a *Agent) request(history []Message) Request {
	return Request{System: a.system, Messages: view(history), Tools: a.specs}
}

// Event types, in the order a turn produces them.
const (
	EventText       = "text"        // Delta
	EventReasoning  = "reasoning"   // Delta
	EventToolCall   = "tool_call"   // ToolCallID, Tool, Input
	EventToolResult = "tool_result" // ToolCallID, Tool, Output (what the model read), IsError, Err (more for the logs)
	EventStep       = "step"        // Messages: what this step added, ready to store
	EventStepFailed = "step_failed" // Err: the model call failed; drop the text and reasoning streamed since the last step
)

// Event is one thing that happened during a turn. It marshals to JSON, so a
// caller can forward it over SSE or a queue; Err is for logs, not for users.
type Event struct {
	Type       string    `json:"type"`
	Delta      string    `json:"delta,omitempty"`
	ToolCallID string    `json:"tool_call_id,omitempty"`
	Tool       string    `json:"tool,omitempty"`
	Input      string    `json:"input,omitempty"`
	Output     string    `json:"output,omitempty"`
	IsError    bool      `json:"is_error,omitempty"`
	Err        string    `json:"err,omitempty"`
	Messages   []Message `json:"messages,omitempty"`
}

// Why a turn ended without an error. Every one of them leaves a valid
// history: the next turn can follow it.
const (
	StopDone        = "done"         // the model answered
	StopLength      = "length"       // the output token limit cut the last answer short
	StopDeadline    = "deadline"     // the context's deadline passed
	StopCancelled   = "cancelled"    // the context was cancelled
	StopPaused      = "paused"       // Between asked to pause; the history ends with the last step's results
	StopStopped     = "stopped"      // the context was cancelled with ErrStopped: a staff member interrupted the turn
	StopLoop        = "loop"         // the same calls gave the same results loopSteps steps in a row
	StopContextFull = "context_full" // the history no longer fits the model's context window
	StopBudget      = "budget"       // the model gateway refused the call: the caller's budget is spent
)

// loopSteps is how many identical steps in a row make a loop.
const loopSteps = 3

type Result struct {
	Messages []Message // the messages this turn added, in order
	Usage    Usage
	Stop     string
}

// Run runs one turn: it calls the model, runs the tools it asks for, and
// repeats until the model answers without calling a tool. There is no step
// limit; the context's deadline and the loop check end a runaway turn.
// emit, which may be nil, receives events as they happen.
//
// Run returns an error only when a model call fails for another reason
// than the context. Result then still holds every step that finished, so
// the caller can store them and the history stays valid.
func (a *Agent) Run(ctx context.Context, t Turn, emit func(Event)) (Result, error) {
	var res Result
	if len(t.History) == 0 {
		return res, errors.New("agent: empty history")
	}
	if r := t.History[len(t.History)-1].Role; r != RoleUser && r != RoleTool {
		return res, fmt.Errorf("agent: history ends with a %s message; want user or tool", r)
	}
	if emit == nil {
		emit = func(Event) {}
	}
	onDelta := func(d Delta) {
		if d.Reasoning != "" {
			emit(Event{Type: EventReasoning, Delta: d.Reasoning})
		}
		if d.Text != "" {
			emit(Event{Type: EventText, Delta: d.Text})
		}
	}

	msgs := slices.Clip(t.History) // appending must not write into the caller's array
	var lastStep string
	same := 0
	for {
		if stop := ctxStop(ctx); stop != "" {
			res.Stop = stop
			return res, nil
		}
		if t.Between != nil {
			add, pause := t.Between(false)
			if len(add) > 0 {
				msgs = append(msgs, add...)
				res.Messages = append(res.Messages, add...)
				emit(Event{Type: EventStep, Messages: add})
			}
			if pause {
				res.Stop = StopPaused
				return res, nil
			}
		}
		req := a.request(msgs)
		if a.cfg.OnRequest != nil {
			a.cfg.OnRequest(req)
		}
		resp, err := a.cfg.Model.Stream(ctx, req, onDelta)
		res.Usage.Add(resp.Usage)
		if err != nil {
			emit(Event{Type: EventStepFailed, Err: err.Error()})
			switch stop := ctxStop(ctx); {
			case stop != "":
				res.Stop = stop
				return res, nil
			case errors.Is(err, ErrContextFull):
				res.Stop = StopContextFull
				return res, nil
			case errors.Is(err, ErrBudgetSpent):
				res.Stop = StopBudget
				return res, nil
			}
			return res, err
		}
		msg := resp.Message
		msg.Role = RoleAssistant

		added := []Message{msg}
		var step strings.Builder
		for _, call := range msg.ToolCalls {
			emit(Event{Type: EventToolCall, ToolCallID: call.ID, Tool: call.Name, Input: call.Input})
			out, isErr, detail := a.runTool(ctx, call)
			emit(Event{Type: EventToolResult, ToolCallID: call.ID, Tool: call.Name, Output: out, IsError: isErr, Err: detail})
			added = append(added, Message{Role: RoleTool, ToolCallID: call.ID, Content: out, IsError: isErr})
			fmt.Fprintf(&step, "%s\x00%s\x00%s\x00", call.Name, call.Input, out)
		}
		msgs = append(msgs, added...)
		res.Messages = append(res.Messages, added...)
		emit(Event{Type: EventStep, Messages: added})

		if step.String() == lastStep {
			same++
		} else {
			lastStep, same = step.String(), 1
		}
		if (resp.Truncated || len(msg.ToolCalls) == 0) && t.Between != nil {
			if add, _ := t.Between(true); len(add) > 0 {
				msgs = append(msgs, add...)
				res.Messages = append(res.Messages, add...)
				emit(Event{Type: EventStep, Messages: add})
				continue
			}
		}
		switch {
		case resp.Truncated:
			res.Stop = StopLength
			return res, nil
		case len(msg.ToolCalls) == 0:
			res.Stop = StopDone
			return res, nil
		case same >= loopSteps:
			res.Stop = StopLoop
			return res, nil
		}
	}
}

// ErrContextFull is what a Model's error wraps when the request does not fit
// the model's context window.
var ErrContextFull = errors.New("the conversation no longer fits the model's context window")

// ErrBudgetSpent is what a Model's error wraps when the model gateway
// refuses the call because the caller's budget is spent (HTTP 402).
var ErrBudgetSpent = errors.New("the model budget is spent")

// ErrStopped is the cause a caller cancels a turn's context with when a
// staff member interrupts it: Run then ends with StopStopped, and a running
// command reads that it was stopped.
var ErrStopped = errors.New("a staff member stopped the turn")

func ctxStop(ctx context.Context) string {
	switch err := ctx.Err(); {
	case errors.Is(err, context.DeadlineExceeded):
		return StopDeadline
	case errors.Is(context.Cause(ctx), ErrStopped):
		return StopStopped
	case err != nil:
		return StopCancelled
	}
	return ""
}

// runTool runs one call and returns what the model reads, whether that is
// an error, and more detail for the logs (a panic's stack).
func (a *Agent) runTool(ctx context.Context, call ToolCall) (out string, isErr bool, detail string) {
	t, ok := a.tools[call.Name]
	if !ok {
		return msgUnknownTool(call.Name, a.names), true, ""
	}
	input := call.Input
	if strings.TrimSpace(input) == "" {
		input = "{}"
	}
	if problem := check(a.schemas[call.Name], input); problem != "" {
		return msgInvalidInput(call.Name, problem), true, ""
	}

	defer func() {
		if r := recover(); r != nil {
			out, isErr, detail = msgPanic(r), true, fmt.Sprintf("panic: %v\n%s", r, debug.Stack())
		}
	}()
	result, err := t.Run(context.WithValue(ctx, callIDKey{}, call.ID), input)
	switch {
	case err != nil:
		return Redact(err.Error()), true, ""
	case strings.TrimSpace(result) == "":
		return msgNoOutput, false, ""
	case len(result) > a.cfg.MaxOutput && a.cfg.SaveOutput != nil:
		path, err := a.cfg.SaveOutput(ctx, call, result)
		if err != nil {
			return Redact(err.Error()), true, ""
		}
		head, tail := Excerpt(result, "")
		return SavedOutput(path, len(result), strings.Count(result, "\n")+1, head, tail), false, ""
	}
	return result, false, ""
}

type callIDKey struct{}

// CallID returns the id of the tool call a tool's Run is answering, such as
// to name a file after it.
func CallID(ctx context.Context) string {
	id, _ := ctx.Value(callIDKey{}).(string)
	return id
}
