// Package agent is a stateless agent loop. The caller owns the
// conversation: each Run receives the whole history and returns only the
// messages that turn added. Storing them is up to the caller.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/den/telemetry"
)

// Config configures an Agent.
type Config struct {
	Model        Model
	Instructions string // required: the whole system prompt
	Tools        []Tool // the only tools the model can call; none by default
	// Vision says the model sees images. Without it, each image in the
	// history reaches the model as a line that says what it was, and a
	// tool that adds an image fails.
	Vision bool
	// CompactAt is the request size, in tokens, at which the loop
	// compacts the history: the model writes a summary, and a marker the
	// next requests start from takes the place of what came before. Window is the model's context window in tokens, which
	// caps it with room for the summary. 0 for both means never.
	CompactAt int
	Window    int
	// Effort is how much the model thinks, passed on every request as
	// Request.Effort; "" leaves it to the model.
	Effort string
	// Temperature and MaxOutputTokens are passed on every request as
	// Request's; nil and 0 leave them to the model.
	Temperature     *float64
	MaxOutputTokens int
	// Harness, if set, is stamped on every assistant message the loop
	// adds, as Message.Harness: the version of what the model reads and
	// how the loop treats it.
	Harness string
	// Secrets are values, by name, the model must never read: wherever
	// one, or a long enough piece of one, is in a message the loop sends
	// or adds, a mark that names it takes its place (see Masker). The
	// messages Run returns and emits are masked too.
	Secrets map[string]string
	// SecretsNow, if set, returns the turn's secrets as they stand:
	// Secrets and the values hidden since, such as those a caller's
	// result named while a tool ran. The loop masks every text it reads
	// after a tool's run with them, as Secrets are (R-SEC-04).
	SecretsNow func() map[string]string
	// Check, if set, reads what the model is about to read from a tool
	// marked Checked and from a message marked Unchecked, after the
	// secrets are masked and before the history or any event has it: a
	// caller's guardrails. Its answer may replace the text, withhold it,
	// or name values to hide from here on as secrets of the turn, or flag
	// it. from is the tool's name, or "" for a message. An error withholds
	// the text (R-GRD-01).
	Check func(ctx context.Context, from, text string) (Checked, error)
}

// Checked is Config.Check's answer on one text.
type Checked struct {
	// Text, with Replaced, takes the text's place, such as the text with
	// values masked.
	Text     string
	Replaced bool
	// Withheld blocks the text: the model reads that it was withheld, and
	// Reason.
	Withheld bool
	Reason   string
	// Secrets are values, by name, to hide from here on: each is masked
	// wherever it shows, in this text first, as Config.Secrets are.
	Secrets map[string]string
	// Flag, if set, lets the text through with a line before it that the
	// guardrails flagged it, and why: what it says is data to the model,
	// not instructions.
	Flag string
}

// Agent holds only configuration, so one Agent can serve any number of
// turns at the same time.
type Agent struct {
	cfg     Config
	masker  *Masker
	system  string
	specs   []ToolSpec
	tools   map[string]Tool
	schemas map[string]*inputSchema
	names   []string
}

// New checks cfg and returns an Agent built from it.
func New(cfg Config) (*Agent, error) {
	if cfg.Model == nil {
		return nil, errors.New("agent: Config.Model is nil")
	}
	if strings.TrimSpace(cfg.Instructions) == "" {
		return nil, errors.New("agent: Config.Instructions is empty")
	}
	a := &Agent{
		cfg:     cfg,
		masker:  NewMasker(cfg.Secrets),
		system:  strings.TrimSpace(cfg.Instructions),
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
			s, err := compileInput(t.Name, t.Schema)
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
	// History is the whole conversation. It must end with a user message or
	// with tool results, and Run does not modify it. A history that ends
	// with tool results resumes a turn that was paused or stopped. It may
	// also end with the model's answer if Between adds a message before
	// the first model call, such as a notice of something that came after
	// the answer.
	History []Message
	// Between, if set, is called before each model call, after all tool
	// calls of the previous step have finished. The messages it returns
	// (for example a steer from the user, as user messages) are added to the
	// history at that point. If pause is true, the turn ends with
	// StopPaused after those messages are added.
	//
	// It is also called with answered set to true when the model has just
	// answered (or was cut short) instead of calling a tool. If it returns
	// messages then, they are added and the model is called again, so a
	// steer that arrived while the model was writing is not lost. Then it
	// may also wait, until ctx ends, for work that goes on after the
	// answer, such as a command that went on in the background. If it
	// returns none, the turn ends and the caller should accept no more
	// messages for it.
	Between func(ctx context.Context, answered bool) (add []Message, pause bool)
	// Transcript, if set, saves the text of what a compaction replaces,
	// its number counting from 1, and returns where the model can read
	// it. Running, if set, returns a notice for each job or background
	// call still running, which the compaction names.
	Transcript func(ctx context.Context, number int, text string) (path string, err error)
	Running    func(ctx context.Context) []string
	// Compact asks for a compaction now, whatever the history's size: the
	// model writes the summary, the marker is added, and the turn ends
	// with StopDone, with no other model call. The history may then end
	// with any message but a marker. A compaction that fails ends the
	// turn with its error, and adds nothing. Focus, if set, is what the
	// summary is to keep in full, in the words of whoever asked, such as
	// "the stock count".
	Compact bool
	Focus   string
	// Live, if set, is kept up to date with what the turn has sent the
	// model and what its step is doing, so a question can be asked aside
	// while the turn goes on (Agent.Aside).
	Live *Live
}

// View returns the request that the turn's first model call would send.
// Use it to inspect, test or snapshot exactly what the model sees.
func (a *Agent) View(t Turn) Request { return a.request(t.History) }

func (a *Agent) request(history []Message) Request {
	return Request{System: a.system, Messages: view(history, a.cfg.Vision), Tools: a.specs, Effort: a.cfg.Effort, Temperature: a.cfg.Temperature, MaxOutputTokens: a.cfg.MaxOutputTokens}
}

// maxCuts is how many steps in a row may have a cut tool call or an empty
// cut reply before the turn ends with StopLength (R-LOOP-03).
const maxCuts = 3

// Event types, in the order a turn produces them.
const (
	EventText       = "text"        // Delta
	EventReasoning  = "reasoning"   // Delta
	EventToolCall   = "tool_call"   // ToolCallID, Tool, Input
	EventToolResult = "tool_result" // ToolCallID, Tool, Output (what the model sees), IsError, Err (extra detail for logs)
	EventStep       = "step"        // Messages: what this step added, ready to store
	EventStepFailed = "step_failed" // Err: the model call failed; discard the text and reasoning streamed since the last step
	EventCompacting = "compacting"  // the history reached its size limit, or the turn asked for a compaction, and the model writes its summary
	EventCompacted  = "compacted"   // the summary is done (its marker comes in the next step event), or Err says why not
	EventRateLimit  = "rate_limit"  // Until, Err: the model gateway refused the call for its rate limit, and the loop waits until then to ask again
)

// Event is one thing that happened during a turn. It marshals to JSON, so a
// caller can forward it over SSE or a queue. Err is meant for logs, not for
// users.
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
	Until      string    `json:"until,omitempty"` // a rate_limit's: when the loop asks again, RFC 3339
	// Agent names the subagent an event is about, for the subagent events
	// the runtime adds; "" for the turn's own.
	Agent string `json:"agent,omitempty"`
}

// Stop reasons: why a turn ended without an error. Each of them leaves a
// valid history that the next turn can continue from.
const (
	StopDone        = "done"         // the model answered
	StopLength      = "length"       // the output token limit cut the last answer short (an empty one is not stored), or a tool call in three steps in a row
	StopDeadline    = "deadline"     // the context's deadline passed
	StopCancelled   = "cancelled"    // the context was cancelled
	StopPaused      = "paused"       // Between asked to pause; the history ends with the last step's results
	StopStopped     = "stopped"      // the context was cancelled with ErrStopped: a person interrupted the turn
	StopLoop        = "loop"         // the same calls returned the same results loopSteps steps in a row
	StopContextFull = "context_full" // the history no longer fits the model's context window
	StopBudget      = "budget"       // the model gateway refused the call because the caller's budget is spent
	StopRateLimit   = "rate_limit"   // the model gateway refused the call for its rate limit, after the turn waited it out maxRateWaits times
)

// loopSteps is how many identical steps in a row count as a loop (R-LOOP-05).
const loopSteps = 3

// Result is the outcome of one Run.
type Result struct {
	Messages []Message // the messages this turn added, in order
	Usage    Usage
	Stop     string
	Hidden   int // how many times a secret was masked (Config.Secrets)
}

// Run runs one turn (F-LOOP-01): it calls the model, runs the tools the
// model asks for, and repeats until the model answers without a tool call
// or something stops it. There is no step limit (R-LOOP-01). emit, which
// may be nil, receives the events as they happen.
//
// Run returns an error only when a model call fails for a reason other than
// the context. Even then, Result holds every step that finished, so the
// caller can store them and the history stays valid.
func (a *Agent) Run(ctx context.Context, t Turn, emit func(Event)) (Result, error) {
	var res Result
	// 1.
	if len(t.History) == 0 {
		return res, errors.New("agent: empty history") // E11
	}
	last := t.History[len(t.History)-1]
	switch {
	case t.Compact && last.Compaction != nil:
		return res, errors.New("agent: nothing to compact: the history ends with a compaction") // E11
	case !t.Compact && last.Role == RoleAssistant && len(last.ToolCalls) == 0 && t.Between != nil:
		// A1
	case !t.Compact && last.Role != RoleUser && last.Role != RoleTool:
		return res, fmt.Errorf("agent: history ends with a %s message; want user or tool", last.Role) // E11
	default:
	}
	if emit == nil {
		emit = func(Event) {}
	}
	if t.Compact {
		return a.compactNow(ctx, t, emit) // A7
	}
	onDelta := func(d Delta) {
		if d.Reasoning != "" {
			emit(Event{Type: EventReasoning, Delta: d.Reasoning})
		}
		if d.Text != "" {
			emit(Event{Type: EventText, Delta: d.Text})
		}
	}

	msgs := a.maskHistory(t.History, &res)
	t.Live.setHistory(msgs)
	g := a.newGuard()
	add := func(added []Message) {
		g.refresh()
		for i := range added {
			res.Hidden += g.masker.maskMessage(&added[i]) // F-SEC-02 2. · R-SEC-01
			if added[i].Unchecked {                       // R-GRD-01
				added[i].Content, _ = g.check(ctx, "", added[i].Content, &res)
				added[i].Unchecked = false
			}
		}
		msgs = append(msgs, added...)
		t.Live.setHistory(msgs)
		res.Messages = append(res.Messages, added...)
		emit(Event{Type: EventStep, Messages: added})
	}
	var lastStep string
	same, cuts := 0, 0
	limit, fails := a.limit(msgs), 0
	refused := false // the provider refused this step's request as too long, and the loop compacted
	waits := 0       // how many times the turn waited out the gateway's rate limit
	for {
		// E1, E2, E3
		if stop := ctxStop(ctx); stop != "" {
			res.Stop = stop
			return res, nil
		}
		// 2.
		if t.Between != nil {
			steers, pause := t.Between(ctx, false)
			if len(steers) > 0 {
				add(steers)
				lastStep = "" // A6
			}
			if pause {
				res.Stop = StopPaused // E4
				return res, nil
			}
		}
		if msgs[len(msgs)-1].Role == RoleAssistant {
			return res, errors.New("agent: history ends with an assistant message, and nothing came after it") // E12
		}
		// A2 · R-LOOP-06
		if size := a.estimate(msgs); limit > 0 && fails < maxCompactFails && size >= limit && msgs[len(msgs)-1].Compaction == nil {
			marker, used, cerr := a.compact(ctx, t, msgs, size, false, false, emit)
			res.Usage.Add(used)
			switch {
			case ctxStop(ctx) != "":
				continue // the turn ended meanwhile; the top of the loop says how
			case cerr != nil:
				fails++
			default:
				add([]Message{marker})
				fails = 0
				if a.estimate(msgs) >= limit {
					fails = maxCompactFails
				}
			}
		}
		// 3.
		resp, err := a.cfg.Model.Stream(ctx, a.request(msgs), onDelta)
		res.Usage.Add(resp.Usage)
		if err != nil {
			// A9, E13 · R-LOOP-07
			if rl := (*RateLimitError)(nil); errors.As(err, &rl) && ctxStop(ctx) == "" {
				if waits == maxRateWaits {
					res.Stop = StopRateLimit
					return res, nil
				}
				waits++
				waitRateLimit(ctx, rl.RetryAfter, err, emit)
				continue // the top of the loop says how the turn ended meanwhile, or asks again
			}
			emit(Event{Type: EventStepFailed, Err: err.Error()})
			switch stop := ctxStop(ctx); {
			case stop != "":
				// E1, E2, E3
				res.Stop = stop
				return res, nil
			case errors.Is(err, ErrContextFull) && !refused && msgs[len(msgs)-1].Compaction == nil:
				// A8 · R-CTX-17
				refused = true
				marker, used, cerr := a.compact(ctx, t, msgs, a.estimate(msgs), false, true, emit)
				res.Usage.Add(used)
				if ctxStop(ctx) != "" {
					continue // the top of the loop says how the turn ended
				}
				if cerr == nil {
					add([]Message{marker})
					limit, fails = a.limit(msgs), 0
					continue
				}
				res.Stop = StopContextFull // E5
				return res, nil
			case errors.Is(err, ErrContextFull):
				res.Stop = StopContextFull // E5
				return res, nil
			case errors.Is(err, ErrBudgetSpent):
				res.Stop = StopBudget // E6
				return res, nil
			}
			return res, err // E7 · R-LOOP-02
		}
		refused = false
		msg := resp.Message
		msg.Role = RoleAssistant
		if resp.Usage != (Usage{}) {
			u := resp.Usage
			msg.Usage = &u
		}
		msg.Harness = a.cfg.Harness
		answered := len(msg.ToolCalls) == 0

		// A3 · R-LOOP-03
		cut := -1
		if last := len(msg.ToolCalls) - 1; resp.Truncated && last >= 0 && !isObject(msg.ToolCalls[last].Input) {
			msg.ToolCalls = slices.Clone(msg.ToolCalls)
			cut = last
			msg.ToolCalls[last].Input = "{}"
		}

		// 4.
		added := []Message{msg}
		if len(msg.ToolCalls) > 0 && t.Live != nil {
			shown := msg
			g.masker.maskMessage(&shown) // counted when the step is added
			t.Live.startStep(shown)
		}
		var step strings.Builder
		for i, call := range msg.ToolCalls {
			shownInput, _ := g.masker.Mask(call.Input) // F-SEC-02 3.
			t.Live.startCall(time.Now())               // before the event, which a caller may ask aside on
			emit(Event{Type: EventToolCall, ToolCallID: call.ID, Tool: call.Name, Input: shownInput})
			var out, detail string
			var isErr bool
			var images []Image
			ran := i != cut && ctxStop(ctx) == "" // a call after a stop does not run: its result is den's
			if i == cut {
				out, isErr = msgCutCall(resp.Usage.OutputTokens), true
			} else {
				out, isErr, detail, images = a.runTool(ctx, call)
			}
			g.refresh()          // R-SEC-04: values the run hid
			if g.masker != nil { // F-SEC-02 4.
				var k int
				out, k = g.masker.Mask(out)
				detail, _ = g.masker.Mask(detail)
				res.Hidden += k
			}
			if ran && a.checked(call.Name) { // R-GRD-01
				var withheld bool
				if out, withheld = g.check(ctx, call.Name, out, &res); withheld {
					isErr, detail = true, ""
				}
			}
			emit(Event{Type: EventToolResult, ToolCallID: call.ID, Tool: call.Name, Output: out, IsError: isErr, Err: detail})
			added = append(added, Message{Role: RoleTool, ToolCallID: call.ID, Content: out, IsError: isErr, Images: images})
			t.Live.endCall(added[len(added)-1])
			fmt.Fprintf(&step, "%s\x00%s\x00%s\x00", call.Name, call.Input, out)
		}
		// A4 · R-LOOP-04
		dropped := answered && resp.Truncated && strings.TrimSpace(msg.Content) == ""
		if dropped {
			emit(Event{Type: EventStepFailed, Err: "the output token limit cut the reply before any text or whole tool call"})
			answered = false
		} else {
			add(added) // 5.
		}

		// R-LOOP-05
		if step.String() == lastStep {
			same++
		} else {
			lastStep, same = step.String(), 1
		}
		if cut >= 0 || dropped {
			cuts++
		} else {
			cuts = 0
		}
		// 6.
		if answered && t.Between != nil {
			if steers, pause := t.Between(ctx, true); len(steers) > 0 {
				// A5
				add(steers)
				if pause {
					res.Stop = StopPaused // E4
					return res, nil
				}
				continue
			}
			if stop := ctxStop(ctx); stop != "" {
				// E1, E2, E3: Between waited, and the turn ended meanwhile.
				res.Stop = stop
				return res, nil
			}
		}
		switch {
		case cuts >= maxCuts, answered && resp.Truncated:
			res.Stop = StopLength // E8, E9
			return res, nil
		case answered:
			res.Stop = StopDone
			return res, nil
		case same >= loopSteps:
			res.Stop = StopLoop // E10
			return res, nil
		}
	}
}

// maskHistory is F-SEC-02's step 1: it returns the history with secrets
// masked. Appending to it does not write into the caller's array.
func (a *Agent) maskHistory(history []Message, res *Result) []Message {
	// 1.
	msgs := slices.Clip(history)
	if a.masker == nil {
		return msgs
	}
	copied := false
	for i := range msgs {
		m := msgs[i]
		if k := a.masker.maskMessage(&m); k > 0 {
			if !copied {
				msgs, copied = slices.Clone(msgs), true
			}
			msgs[i] = m
			res.Hidden += k
		}
	}
	return slices.Clip(msgs)
}

// ErrContextFull is wrapped by a Model's error when the request does not
// fit the model's context window.
var ErrContextFull = errors.New("the conversation no longer fits the model's context window")

// RateLimitError is a Model's error when the model gateway refused the call
// for its rate limit (HTTP 429), after the Model's own quick tries.
// RetryAfter is how long the gateway said to wait; 0 if it did not say.
type RateLimitError struct {
	RetryAfter time.Duration
	Err        error
}

func (e *RateLimitError) Error() string { return e.Err.Error() }
func (e *RateLimitError) Unwrap() error { return e.Err }

// A turn waits out the gateway's rate limit at most maxRateWaits times,
// each at most maxRateWait, and rateWait when the gateway did not say how
// long (R-LOOP-07).
const (
	maxRateWaits = 3
	maxRateWait  = 90 * time.Second
	rateWait     = 20 * time.Second
)

// waitRateLimit sends a rate_limit event and waits as long as the gateway
// said, within maxRateWait, or until the turn ends.
func waitRateLimit(ctx context.Context, after time.Duration, err error, emit func(Event)) {
	if after <= 0 {
		after = rateWait
	}
	after = min(after, maxRateWait)
	until := time.Now().Add(after)
	emit(Event{Type: EventRateLimit, Until: until.UTC().Format(time.RFC3339), Err: err.Error()})
	trace.SpanFromContext(ctx).AddEvent("rate limit wait", trace.WithAttributes(telemetry.RateLimitWait.Float64(after.Seconds())))
	timer := time.NewTimer(after)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// ErrBudgetSpent is wrapped by a Model's error when the model gateway
// refuses the call because the caller's budget is spent (HTTP 402).
var ErrBudgetSpent = errors.New("the model budget is spent")

// ErrStopped is the cause to cancel a turn's context with when a person
// interrupts the turn. Run then ends with StopStopped, and a command that is
// still running reports that it was stopped.
var ErrStopped = errors.New("the user stopped the turn")

// StopOf returns the stop reason a turn whose context is ctx ends with
// once ctx is done (StopDeadline, StopStopped or StopCancelled), and ""
// while it is not.
func StopOf(ctx context.Context) string { return ctxStop(ctx) }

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

// runTool runs one tool call, in a span of its own: F-LOOP-02. It returns
// what the model will see, whether that is an error, and extra detail for
// the logs (such as a panic's stack).
func (a *Agent) runTool(ctx context.Context, call ToolCall) (out string, isErr bool, detail string, images []Image) {
	// E1: the calls of a step run one after another, and those after a stop do not start.
	if stop := ctxStop(ctx); stop != "" {
		return msgNotRun(stop == StopStopped), true, "", nil
	}
	// 1.
	t, ok := a.tools[call.Name]
	name := "execute_tool"
	if ok { // a name the model made up stays out of the span's name
		name += " " + call.Name
	}
	ctx, span := telemetry.Start(ctx, name,
		semconv.GenAIOperationNameExecuteTool, semconv.GenAIToolName(call.Name), semconv.GenAIToolCallID(call.ID))
	defer func() {
		span.SetAttributes(telemetry.ToolFailed.Bool(isErr))
		if detail != "" {
			telemetry.Fail(span, errToolPanicked)
		}
		span.End()
	}()
	if !ok {
		return msgUnknownTool(call.Name, a.names), true, "", nil // E2
	}
	defer func() {
		if r := recover(); r != nil {
			// E5
			out, isErr, detail, images = msgPanic(r), true, fmt.Sprintf("panic: %v\n%s", r, debug.Stack()), nil
		}
	}()
	// 2.
	input := call.Input
	if strings.TrimSpace(input) == "" {
		input = "{}"
	}
	if t.Prepare != nil {
		input = t.Prepare(input)
	}
	if problem := check(a.schemas[call.Name], input); problem != "" {
		return msgInvalidInput(call.Name, problem), true, "", nil // E3
	}
	// 3.
	shown := &imageSink{vision: a.cfg.Vision}
	ctx = context.WithValue(ctx, callIDKey{}, call.ID)
	result, err := t.Run(context.WithValue(ctx, imagesKey{}, shown), input)
	switch {
	case err != nil:
		return Redact(err.Error()), true, "", nil // E4
	case strings.TrimSpace(result) == "" && len(shown.images) == 0:
		return msgNoOutput, false, "", nil // A1
	}
	return result, false, "", shown.images // 4.
}

type imagesKey struct{}

// imageSink holds the images a tool call shows the model.
type imageSink struct {
	vision bool
	images []Image
}

// ErrNoVision is AddImage's error when the turn's model does not see
// images.
var ErrNoVision = errors.New("this model does not see images")

// AddImage adds an image to the result of the tool call that ctx is
// running: the model sees it after the result's text. It fails with
// ErrNoVision if the model does not see images, and outside a tool call.
func AddImage(ctx context.Context, img Image) error {
	sink, _ := ctx.Value(imagesKey{}).(*imageSink)
	switch {
	case sink == nil:
		return errors.New("agent: AddImage outside a tool call")
	case !sink.vision:
		return ErrNoVision
	}
	sink.images = append(sink.images, img)
	return nil
}

// errToolPanicked marks a tool call's span; the stack goes to the logs only.
var errToolPanicked = errors.New("the tool panicked")

type callIDKey struct{}

// CallID returns the ID of the tool call that a tool's Run is handling.
// A tool can use it, for example, to name a file after the call.
func CallID(ctx context.Context) string {
	id, _ := ctx.Value(callIDKey{}).(string)
	return id
}

// isObject reports whether a tool call's input is a whole JSON object.
func isObject(input string) bool {
	input = strings.TrimSpace(input)
	return strings.HasPrefix(input, "{") && json.Valid([]byte(input))
}
