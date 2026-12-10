package client

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/den-agent/den/api"
	"github.com/den-agent/den/source"
)

// Source is a set of tools that the model runs as one command in the
// sandbox, named after the source: `shop listOrders status=open`. Each tool
// carries the handler that runs it (R-CLIENT-01).
//
// Register a source's tools once, and give each turn the ones it may use
// with Only.
type Source struct {
	name  string
	tools []Tool
	kind  int // kindTools, or one of den's own, whose spec den writes
}

// The kinds of a Source.
const (
	kindTools   = iota
	kindMemory  // den's memory tool (NewMemory)
	kindSkills  // the skills' bundles (SkillURLs)
	kindPlugins // the plugins' bundles (PluginURLs)
	kindEgress  // the hosts a turn asks for (Egress)
	kindGuard   // the check of what the model reads from the sandbox (Guard)
)

// NewSource returns a source named name, which must be lowercase letters,
// digits and -, and not a command the sandbox already has.
func NewSource(name string, tools ...Tool) *Source {
	return &Source{name: name, tools: tools}
}

// MemoryFull returns the error for a memory update that would take the
// notes to need bytes, over the runtime's budget, counted with
// agent.MemoryBytes: nothing was saved. The model reads it and makes room,
// by merging, shortening or deleting notes, in another call.
func MemoryFull(need, budget int) error {
	return fmt.Errorf("memory is full: nothing was saved; the notes would take %d of %d bytes", need, budget)
}

// NewMemory returns den's memory tool, run by update: give it to Start
// and the turn offers `memory update`, with the system prompt's section on
// when to use it (api.TurnRequest.MemoryTool). den writes the tool's
// schemas and description; update keeps the notes. It applies a call as a
// whole or not at all, may hold it for a person and return Declined, and
// returns the ids it gave the added notes, in their order. The notes go
// back to the model on a later user message (agent.Message.Memory).
func NewMemory(update func(ctx context.Context, u api.MemoryUpdate) (api.MemoryUpdated, error)) *Source {
	run := func(ctx context.Context, input json.RawMessage) (Result, error) {
		var u api.MemoryUpdate
		if err := json.Unmarshal(input, &u); err != nil {
			return Result{}, fmt.Errorf("memory update: read the input: %w", err)
		}
		out, err := update(ctx, u)
		if err != nil {
			return Result{}, err
		}
		if len(out.Added) != len(u.Add) {
			return Result{}, fmt.Errorf("memory update: the caller gave %d ids for %d added notes", len(out.Added), len(u.Add))
		}
		if out.Added == nil {
			out.Added = []string{}
		}
		data, err := json.Marshal(out)
		return Result{JSON: data}, err
	}
	return &Source{name: api.MemorySource, kind: kindMemory, tools: []Tool{{Spec: source.Tool{Name: api.MemoryTool}, Run: run}}}
}

// SkillURLs returns the source that gives the runtime the bundles of the
// turn's skills, which a turn with skills needs. When the model loads a
// skill whose bundle the runtime lacks, the runtime calls url with the
// skill as the turn gave it, and fetches the bundle from the URL it
// returns, such as a presigned GET on the caller's bucket, valid for a few
// minutes: it is used at once. The URL must be at one of the runtime's
// origins (SKILLS_ORIGINS). An error, or Declined, fails the load, and the
// model reads why. CallOf tells url whose turn it is.
func SkillURLs(url func(ctx context.Context, skill api.Skill) (string, error)) *Source {
	run := func(ctx context.Context, input json.RawMessage) (Result, error) {
		var sk api.Skill
		if err := json.Unmarshal(input, &sk); err != nil {
			return Result{}, fmt.Errorf("skill url: read the input: %w", err)
		}
		u, err := url(ctx, sk)
		if err != nil {
			return Result{}, err
		}
		data, err := json.Marshal(api.SkillURL{URL: u})
		return Result{JSON: data}, err
	}
	return &Source{name: api.SkillSource, kind: kindSkills, tools: []Tool{{Spec: source.Tool{Name: api.SkillURLTool}, Run: run}}}
}

// PluginURLs returns the source that gives the runtime the bundles of the
// turn's plugins, which a turn with plugins needs, as SkillURLs does for
// skills: when the model loads a plugin's skill and the runtime lacks the
// plugin's bundle, it calls url with the plugin as the turn gave it,
// without its skills, and fetches the bundle (plugin.Pack) from the URL it
// returns.
func PluginURLs(url func(ctx context.Context, p api.Plugin) (string, error)) *Source {
	run := func(ctx context.Context, input json.RawMessage) (Result, error) {
		var p api.Plugin
		if err := json.Unmarshal(input, &p); err != nil {
			return Result{}, fmt.Errorf("plugin url: read the input: %w", err)
		}
		u, err := url(ctx, p)
		if err != nil {
			return Result{}, err
		}
		data, err := json.Marshal(api.PluginURL{URL: u})
		return Result{JSON: data}, err
	}
	return &Source{name: api.PluginSource, kind: kindPlugins, tools: []Tool{{Spec: source.Tool{Name: api.PluginURLTool}, Run: run}}}
}

// Egress returns the source that answers whether a turn's commands may
// reach a host not in api.Egress.Hosts, which a turn with Egress.Ask
// needs. The runtime calls ask once a turn for each such host, while the
// connection waits; ask usually asks the person in the chat and waits for
// the answer. nil allows the host; Declined declines it, and the model
// reads the reason. Any other error refuses the connection without an
// answer, so the next one asks again. The answer holds for the rest of the
// turn: one that holds longer is the caller's to keep, and to send in
// Hosts on later turns. CallOf tells ask whose turn it is.
func Egress(ask func(ctx context.Context, a api.EgressAsk) error) *Source {
	run := func(ctx context.Context, input json.RawMessage) (Result, error) {
		var a api.EgressAsk
		if err := json.Unmarshal(input, &a); err != nil {
			return Result{}, fmt.Errorf("egress ask: read the input: %w", err)
		}
		if err := ask(ctx, a); err != nil {
			return Result{}, err
		}
		return Result{}, nil
	}
	return &Source{name: api.EgressSource, kind: kindEgress, tools: []Tool{{Spec: source.Tool{Name: api.EgressAskTool}, Run: run}}}
}

// Guard returns the source that checks what the model is about to read
// from the sandbox, before it joins the history: a caller's guardrails
// (api.TurnRequest.Guard, which Start sets when the turn has this
// source). The runtime calls check with each text, its secrets already
// masked, and waits. A zero answer lets the text through; one with Text
// or Secrets changes it, and Flag marks it (api.GuardAnswer). Declined withholds the text,
// and the model reads the reason; any other error withholds it too.
// CallOf tells check whose turn it is.
func Guard(check func(ctx context.Context, text string) (api.GuardAnswer, error)) *Source {
	run := func(ctx context.Context, input json.RawMessage) (Result, error) {
		var in api.GuardCheck
		if err := json.Unmarshal(input, &in); err != nil {
			return Result{}, fmt.Errorf("guard check: read the input: %w", err)
		}
		ans, err := check(ctx, in.Text)
		if err != nil {
			return Result{}, err
		}
		if ans.Text == nil && len(ans.Secrets) == 0 && ans.Flag == "" {
			return Result{}, nil
		}
		out, err := json.Marshal(ans)
		return Result{JSON: out}, err
	}
	return &Source{name: api.GuardSource, kind: kindGuard, tools: []Tool{{Spec: source.Tool{Name: api.GuardCheckTool}, Run: run}}}
}

// Name returns the source's name.
func (s *Source) Name() string { return s.name }

// Only returns the source with only the named tools, in the source's
// order. Names it does not have are skipped.
func (s *Source) Only(names ...string) *Source {
	out := &Source{name: s.name, kind: s.kind}
	for _, t := range s.tools {
		if slices.Contains(names, t.Spec.Name) {
			out.tools = append(out.tools, t)
		}
	}
	return out
}

// Run runs the named tool's handler outside a turn, as a call would, for
// a caller that carries out a call a person approved later. The input is
// not checked against the tool's schema: it was when the call was made. A
// panic in the handler is the error, and so is a tool the source does not
// have. With no turn, CallOf gives the zero Call and a File in the input
// cannot be opened, so the handler finds the user by ctx. An mcpsource
// gate runs again, so it must let the approved call through, such as by a
// value in ctx.
func (s *Source) Run(ctx context.Context, tool string, input json.RawMessage) (Result, error) {
	return run(ctx, []*Source{s}, api.Call{Source: s.name, Tool: tool, Input: input})
}

func (s *Source) find(name string) (Tool, bool) {
	for _, t := range s.tools {
		if t.Spec.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

// Tool is a tool and its handler. NewTool builds one from Go types; build
// one directly for a tool whose schemas are written by hand.
type Tool struct {
	Spec source.Tool
	// Run runs a call. Its input has been checked against
	// Spec.InputSchema. An error's text is what the model reads, so it
	// should say what failed and why ("order SN-1 is in state shipped").
	Run func(ctx context.Context, input json.RawMessage) (Result, error)
}

// Result is what a call that did not fail returns.
type Result struct {
	// JSON is the result. Empty means the tool returns nothing, which the
	// model reads as "ok".
	JSON json.RawMessage
	// Pending means the call was accepted but has not finished, such as a
	// job the tool queued: what it asked for may still fail.
	Pending bool
	// Awaiting means a person must decide on the call and has not yet:
	// it has not run, and JSON, if any, says which request it is (an id
	// the person or a later decision can name). Send the decision once
	// it is made and acted on, as an api.Decision on a later turn or a
	// steer (Message.Decisions). A tool that holds the call while a person
	// may answer at once returns this past its wait. Source.Run carries
	// out the call once it is approved.
	Awaiting bool
	// Attachments are files that come with the result, such as an image
	// the tool made, each at a URL the runtime fetches it from into the
	// workspace (api.Attachment).
	Attachments []api.Attachment
	// Secrets are values in JSON to hide from the model from here on, as
	// the turn's secrets are (api.CallResult.Secrets): the command gets
	// JSON as it is, the model reads each value's mark, and later
	// commands have it as $NAME. Send them in the turn's Secrets on
	// later turns.
	Secrets []api.Secret
}

// Declined returns the error for a call that a person reviewed and said
// no to, so it did not run. A tool that holds a change for a person's
// approval waits for their answer and returns this when they decline;
// the model reads that the call was declined, with the reason, and that
// it must not do the same another way. reason may be "".
func Declined(reason string) error { return &DeclinedError{Reason: reason} }

// DeclinedError is the error Declined returns.
type DeclinedError struct{ Reason string }

func (e *DeclinedError) Error() string {
	if e.Reason == "" {
		return "declined"
	}
	return "declined: " + e.Reason
}

// Awaiting returns the error for a call a person must decide on and has
// not yet, the counterpart of Declined for a handler or an mcpsource gate
// that cannot return a Result: the call's result is Result.Awaiting, with
// output, if any, as its JSON (a request id).
func Awaiting(output json.RawMessage) error { return &AwaitingError{Output: output} }

// AwaitingError is the error Awaiting returns.
type AwaitingError struct{ Output json.RawMessage }

func (*AwaitingError) Error() string { return "awaiting a person's decision" }

// Option sets something about a tool built with NewTool.
type Option func(*options)

type options struct {
	description string
	schemas     *jsonschema.ForOptions
}

// Description gives the tool a longer description, which the model reads
// with `<source> help <tool>`. The summary is what the tool list shows.
func Description(text string) Option { return func(o *options) { o.description = text } }

// Schemas passes opts to jsonschema.For when the tool's schemas are built,
// for example TypeSchemas that give a Go type its own schema.
func Schemas(opts *jsonschema.ForOptions) Option { return func(o *options) { o.schemas = opts } }

// NewTool builds a tool whose input is decoded into In and whose result is
// Out, encoded as JSON. The schemas come from jsonschema.For: properties
// follow field order, the json tag names each one, omitempty or omitzero
// makes it optional, the jsonschema tag describes it, and no other input
// properties are allowed. A tool whose Out is struct{} returns nothing.
//
// It panics if no schema can be built for In or Out, which is a bug in the
// tool's code.
func NewTool[In, Out any](name, summary string, run func(ctx context.Context, in In) (Out, error), opts ...Option) Tool {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	nothing := reflect.TypeFor[Out]() == reflect.TypeFor[struct{}]()
	spec := source.Tool{Name: name, Summary: summary, Description: o.description, InputSchema: schemaOf[In](name, o.schemas)}
	if !nothing {
		spec.OutputSchema = schemaOf[Out](name, o.schemas)
	}
	return Tool{Spec: spec, Run: func(ctx context.Context, input json.RawMessage) (Result, error) {
		var in In
		if err := json.Unmarshal(input, &in); err != nil {
			return Result{}, fmt.Errorf("%s: read the input: %w", name, err)
		}
		out, err := run(ctx, in)
		if err != nil {
			return Result{}, err
		}
		var res Result
		if !nothing {
			if res.JSON, err = json.Marshal(out); err != nil {
				return Result{}, fmt.Errorf("%s: encode the result: %w", name, err)
			}
		}
		return res, nil
	}}
}

func schemaOf[T any](tool string, opts *jsonschema.ForOptions) json.RawMessage {
	o := jsonschema.ForOptions{}
	if opts != nil {
		o = *opts
	}
	o.TypeSchemas = maps.Clone(o.TypeSchemas)
	if o.TypeSchemas == nil {
		o.TypeSchemas = map[reflect.Type]*jsonschema.Schema{}
	}
	if _, ok := o.TypeSchemas[fileType]; !ok {
		o.TypeSchemas[fileType] = &jsonschema.Schema{Type: "string", Format: api.WorkspacePath}
	}
	s, err := jsonschema.For[T](&o)
	if err != nil {
		panic(fmt.Sprintf("client: schema of tool %s: %v", tool, err))
	}
	data, err := json.Marshal(s)
	if err != nil {
		panic(fmt.Sprintf("client: schema of tool %s: %v", tool, err))
	}
	return data
}

// Call says which call a handler runs.
type Call struct {
	ConversationID string
	TurnID         string
	ID             string // the call's ID in the turn
	Source         string
	Tool           string
	Agent          string // the subagent that made the call; "" means the turn's own model
	ToolCallID     string // the tool call whose command made the call (R-CALL-16); "" for none
}

type (
	callKey   struct{}
	clientKey struct{}
)

// CallOf returns the call that a handler's context belongs to, so the
// handler can find the turn's user and act with their rights.
func CallOf(ctx context.Context) Call {
	c, _ := ctx.Value(callKey{}).(Call)
	return c
}

// run runs a call with the tool that matches it: F-CLIENT-03's steps 2
// and 3. A panic in the handler becomes the call's error.
func run(ctx context.Context, sources []*Source, c api.Call) (res Result, err error) {
	// 2.
	var t Tool
	ok := false
	for _, s := range sources {
		if s.name == c.Source {
			t, ok = s.find(c.Tool)
			break
		}
	}
	if !ok {
		return Result{}, fmt.Errorf("%s has no tool %s", c.Source, c.Tool) // E1
	}
	defer func() {
		if p := recover(); p != nil { // A3 · R-CLIENT-02
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return t.Run(ctx, c.Input) // 3.
}
