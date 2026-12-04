package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/source"
	"github.com/den-agent/harness/telemetry"
)

// DefaultToolCommand is the path of agent-tool (cmd/agent-tool) inside the
// sandbox, as installed in the runtime's image.
const DefaultToolCommand = "/usr/local/bin/agent-tool"

// toolSocket is the name of the broker's socket in the sandbox's
// SocketDir. toolSocketEnv is the environment variable that tells
// agent-tool where to find it.
const (
	toolSocket    = "tools.sock"
	toolSocketEnv = "AGENT_TOOLS_SOCKET"
)

var sourceName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// systemPath is the part of the sandbox's PATH that comes before its own
// commands. It matches the host, since the sandbox mounts the host's /usr.
var systemPath = []string{"/usr/local/go/bin", "/usr/local/bin", "/usr/bin", "/bin"}

// opened is one of a turn's tool sources, with its tools' schemas
// compiled.
type opened struct {
	name  string
	list  []source.Tool   // in the caller's order
	tools map[string]tool // by name
}

// tool is a source's tool with its schemas compiled. nil means none.
type tool struct {
	source.Tool

	input, output *agent.Schema
}

// openSources checks a turn's tool sources and compiles their tools'
// schemas. If the caller sent something wrong, it says what, and the turn
// is refused: a source's name must be a plain command name that the
// sandbox does not already have (the system command would come first on
// PATH), and each tool needs a name that agent-tool can take and schemas
// that compile.
func openSources(list []api.Source) (out []*opened, problem string) {
	seen := map[string]bool{}
	for _, src := range list {
		switch {
		case !sourceName.MatchString(src.Name) || src.Name == "agent-tool":
			return nil, fmt.Sprintf("source %q: a source's name must be lowercase letters, digits and -, at most 32", src.Name)
		case seen[src.Name]:
			return nil, fmt.Sprintf("two sources named %q", src.Name)
		case len(src.Tools) == 0:
			return nil, fmt.Sprintf("source %q has no tools", src.Name)
		}
		seen[src.Name] = true
		for _, dir := range systemPath {
			if _, err := os.Stat(filepath.Join(dir, src.Name)); err == nil {
				return nil, fmt.Sprintf("source %q: the sandbox already has a command of that name (%s)", src.Name, dir)
			}
		}
		o := &opened{name: src.Name, tools: map[string]tool{}}
		for _, t := range src.Tools {
			if !source.ValidName(t.Name) {
				return nil, fmt.Sprintf("source %q, tool %q: a tool's name must be letters, digits, _, . and -, start with a letter, and not be help", src.Name, t.Name)
			}
			if _, dup := o.tools[t.Name]; dup {
				return nil, fmt.Sprintf("source %q has two tools named %q", src.Name, t.Name)
			}
			tl, err := compileTool(t)
			if err != nil {
				return nil, fmt.Sprintf("source %q, tool %q: %v", src.Name, t.Name, err)
			}
			o.tools[t.Name] = tl
			o.list = append(o.list, t)
		}
		out = append(out, o)
	}
	return out, ""
}

func compileTool(t source.Tool) (tool, error) {
	out := tool{Tool: t}
	var err error
	if len(t.InputSchema) > 0 {
		if out.input, err = agent.CompileSchema(t.Name, t.InputSchema); err != nil {
			return out, fmt.Errorf("input schema: %w", err)
		}
	}
	if len(t.OutputSchema) > 0 {
		if out.output, err = agent.CompileSchema(t.Name, t.OutputSchema); err != nil {
			return out, fmt.Errorf("output schema: %w", err)
		}
	}
	return out, nil
}

// attachedHeader holds, path-escaped, what agent-tool prints after a
// result to say where its attachments are.
const attachedHeader = "Agent-Attached"

// broker serves agent-tool on a unix socket, for one turn:
//
//	GET  /v1/sources/{source}               returns {"tools": [...]}
//	POST /v1/sources/{source}/tools/{tool}  takes the input, returns the result
//
// It checks the input against the tool's input schema, hands the call to
// the caller (a "call" event, answered by a CallResult), and checks the
// result against the output schema. An error is returned as text/plain,
// which agent-tool prints for the model; so is a declined call, as 403. A
// pending result has the header Agent-Pending: true, and one with
// attachments the header Agent-Attached. Each call is a span, a
// child of the turn's.
type broker struct {
	sources []*opened
	turn    *running
	ctx     context.Context //nolint:containedctx // the turn's, which a background call waits in
	span    trace.Span      // the turn's
	emit    func(event string, v any)
	log     *slog.Logger
	// workspace returns the workspace's directory, once the sandbox has
	// started; filesDir is where the files calls give the caller are
	// kept, at most maxFileBytes a call.
	workspace    func(ctx context.Context) (string, error)
	filesDir     string
	maxFileBytes int64
	origins      []string // where a result's attachments may be fetched from
	// agent is the subagent whose sandbox the broker serves, which its calls
	// name; "" for the turn's own. subagents, if set, runs agent-run's
	// subagents (experiment 0054).
	agent     string
	subagents *subagents
}

func (b *broker) serve(path string) (func(), error) {
	if b.turn == nil {
		return nil, errors.New("a turn with tool sources needs a caller to run its calls")
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	if err != nil {
		return nil, err
	}
	byName := map[string]*opened{}
	for _, o := range b.sources {
		byName[o.name] = o
	}
	// find returns the source a request names, or answers it and returns
	// nil.
	find := func(w http.ResponseWriter, r *http.Request) *opened {
		o := byName[r.PathValue("source")]
		if o == nil {
			http.Error(w, msgNoSource(r.PathValue("source")), http.StatusNotFound)
			return nil
		}
		return o
	}
	mux := http.NewServeMux()
	if b.subagents != nil {
		mux.HandleFunc("POST /v1/agents", b.subagents.serve)
		mux.HandleFunc("POST /v1/agents/{id}/steer", b.subagents.steer)
		mux.HandleFunc("POST /v1/agents/{id}/stop", b.subagents.stopOne)
	}
	mux.HandleFunc("GET /v1/sources/{source}", func(w http.ResponseWriter, r *http.Request) {
		o := find(w, r)
		if o == nil {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"tools": o.list})
	})
	mux.HandleFunc("POST /v1/sources/{source}/tools/{tool}", func(w http.ResponseWriter, r *http.Request) {
		o := find(w, r)
		if o == nil {
			return
		}
		name := r.PathValue("tool")
		t, ok := o.tools[name]
		if !ok {
			http.Error(w, msgNoTool(o.name, name), http.StatusNotFound)
			return
		}
		// The span belongs to the turn. A call's request ends with the
		// command, and a background call's span goes on after it.
		ctx, span := telemetry.Start(trace.ContextWithSpan(r.Context(), b.span), "call "+o.name+" "+name,
			telemetry.Source.String(o.name), semconv.GenAIToolName(name), telemetry.Background.Bool(t.Background))
		input, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
		if err != nil {
			telemetry.Fail(span, err)
			span.End()
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		in := strings.TrimSpace(string(input))
		if in == "" {
			in = "{}"
		}
		if problem := t.input.CheckInput(name, in); problem != "" {
			telemetry.Fail(span, errors.New("the input breaks the tool's schema"))
			span.End()
			http.Error(w, problem, http.StatusBadRequest)
			return
		}
		in, files, problem := b.takeFiles(ctx, t, in, r.Header.Get(cwdHeader))
		if problem != "" {
			telemetry.Fail(span, errors.New("a file the input names cannot be given"))
			span.End()
			http.Error(w, problem, http.StatusBadRequest)
			return
		}
		if t.Background {
			// The call goes on without the command: its result comes as
			// a notice once the model has answered (experiment 0020).
			bctx := trace.ContextWithSpan(context.WithoutCancel(b.ctx), span)
			id, wait := b.send(bctx, o.name, name, json.RawMessage(in), files)
			b.turn.startBackground(id, o.name+" "+name)
			go func() {
				defer span.End()
				start := time.Now()
				res, werr := b.wait(b.ctx, id, wait, nil)
				out := b.outcome(bctx, o.name, t, res, werr, time.Since(start))
				notice := agent.Message{Role: agent.RoleUser, Notice: true, Content: msgBackgroundEnded(id, o.name, name, out)}
				if o.name == api.MemorySource && name == api.MemoryTool {
					notice.MemoryChange = memoryChange(in, out)
				}
				b.turn.endBackground(id, notice)
			}()
			w.Header().Set("Agent-Background", id)
			w.WriteHeader(http.StatusOK)
			return
		}
		defer span.End()
		start := time.Now()
		id, wait := b.send(ctx, o.name, name, json.RawMessage(in), files)
		res, err := b.wait(ctx, id, wait, b.turn.pausing)
		out := b.outcome(ctx, o.name, t, res, err, time.Since(start))
		if out.status != http.StatusOK {
			http.Error(w, out.text, out.status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if out.pending {
			w.Header().Set("Agent-Pending", "true")
		}
		if out.attached != "" {
			w.Header().Set(attachedHeader, url.PathEscape(out.attached))
		}
		_, _ = w.Write(out.output)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			b.log.Warn("tool broker", "error", err)
		}
	}()
	return func() { _ = srv.Close() }, nil
}

// errToolFailed marks the span of a call whose tool returned an error.
var errToolFailed = errors.New("the tool returned an error")

// send hands a call to the caller, with ctx's trace context, and returns
// its ID and where its result comes. The files its input gives can be
// downloaded from the moment the caller sees the call.
func (b *broker) send(ctx context.Context, src, tool string, input json.RawMessage, files []callFile) (id string, wait chan api.CallResult) {
	t := b.turn
	t.mu.Lock()
	t.nextID++
	id = "call-" + strconv.Itoa(t.nextID)
	wait = make(chan api.CallResult, 1)
	t.calls[id] = wait
	if len(files) > 0 {
		byID := make(map[string]callFile, len(files))
		for _, f := range files {
			byID[f.ID] = f
		}
		t.files[id] = byID
	}
	t.mu.Unlock()
	trace.SpanFromContext(ctx).SetAttributes(semconv.GenAIToolCallID(id))
	b.emit(api.EventCall, api.Call{ID: id, Source: src, Tool: tool, Input: input, Agent: b.agent, TraceContext: telemetry.Inject(ctx)})
	return id, wait
}

// wait waits for a call's result, for as long as the caller takes: ctx
// ends only when the command that made the call is killed or the turn
// ends. A command that outlasts its own timeout goes on as a job, so a
// call that waits for a person is not cut off. Once pausing is closed it
// waits no more and returns errPaused: a pause does not wait on a person.
func (b *broker) wait(ctx context.Context, id string, wait chan api.CallResult, pausing <-chan struct{}) (api.CallResult, error) {
	defer func() {
		b.turn.mu.Lock()
		delete(b.turn.calls, id)
		files := b.turn.files[id]
		delete(b.turn.files, id)
		b.turn.mu.Unlock()
		for _, f := range files {
			_ = os.Remove(f.local)
		}
	}()
	select {
	case res := <-wait:
		return res, nil
	case <-ctx.Done():
		return api.CallResult{}, ctx.Err()
	case <-pausing:
		return api.CallResult{}, errPaused
	}
}

// errPaused is a call whose result had not come when the turn paused.
var errPaused = errors.New("the turn paused before the call's result came")

// outcome is what the model reads of a call's result: the output, or an
// error with the status agent-tool gets it with. It logs the call, and
// marks its span.
type outcome struct {
	output   []byte
	pending  bool
	status   int    // http.StatusOK, or the status of an error
	text     string // the error, when status is not OK
	attached string // where the result's attachments are, for the model
}

func (b *broker) outcome(ctx context.Context, src string, t tool, res api.CallResult, err error, took time.Duration) outcome {
	span := trace.SpanFromContext(ctx)
	name, dur := t.Name, took.Round(time.Millisecond).String()
	switch {
	case errors.Is(err, errPaused): // not a fault: the caller may still do it
		span.SetAttributes(telemetry.Paused.Bool(true))
		b.log.InfoContext(ctx, "tool", "source", src, "tool", name, "paused", true, "took", dur)
		return outcome{status: http.StatusConflict, text: msgCallPaused(src, name)}
	case err != nil: // the command was killed, or the turn ended: den's own words
		telemetry.Fail(span, err)
	case res.Declined != nil: // not a fault: a person said no
		span.SetAttributes(telemetry.Declined.Bool(true))
		b.log.InfoContext(ctx, "tool", "source", src, "tool", name, "declined", true, "took", dur)
		return outcome{status: http.StatusForbidden, text: agent.Redact(msgDeclined(src, name, res.Declined.Reason))}
	case res.Awaiting: // not a fault: a person will decide
		span.SetAttributes(telemetry.Awaiting.Bool(true))
		b.log.InfoContext(ctx, "tool", "source", src, "tool", name, "awaiting", true, "took", dur)
		return outcome{status: http.StatusAccepted, text: agent.Redact(msgAwaiting(src, name, res.Output))}
	case res.Error != "": // the caller's words are the tool's output, which stays out of the trace
		telemetry.Fail(span, errToolFailed)
		err = errors.New(res.Error)
	default:
	}
	if err != nil {
		msg := agent.Redact(err.Error())
		b.log.InfoContext(ctx, "tool", "source", src, "tool", name, "error", msg, "took", dur)
		return outcome{status: http.StatusBadGateway, text: msg}
	}
	// A pending result, or an empty one, has no body to check.
	if sch := t.output; sch != nil && !res.Pending && strings.TrimSpace(string(res.Output)) != "" {
		if problem := sch.CheckValue(string(res.Output)); problem != "" {
			telemetry.Fail(span, errors.New("the result breaks the tool's output schema"))
			b.log.WarnContext(ctx, "tool", "source", src, "tool", name, "output_schema", problem, "took", dur)
			return outcome{status: http.StatusBadGateway, text: msgBadOutput(src, name, problem)}
		}
	}
	span.SetAttributes(telemetry.Pending.Bool(res.Pending))
	b.log.InfoContext(ctx, "tool", "source", src, "tool", name, "pending", res.Pending, "took", dur)
	return outcome{output: res.Output, pending: res.Pending, status: http.StatusOK, attached: b.attach(ctx, res.Attachments)}
}

// attach fetches a result's attachments into the workspace, and returns
// what tells the model where they are.
func (b *broker) attach(ctx context.Context, list []api.Attachment) string {
	if len(list) == 0 {
		return ""
	}
	trace.SpanFromContext(ctx).SetAttributes(telemetry.Attachments.Int(len(list)))
	dir, err := b.workspace(ctx)
	if err != nil {
		out := make([]attached, len(list))
		for i, a := range list {
			out[i] = attached{name: a.Name, err: err}
		}
		return msgAttached(false, out)
	}
	return msgAttached(false, attach(ctx, dir, b.origins, list, b.maxFileBytes))
}

// callResult takes a call's result from the caller. It is refused if no
// such call is waiting: the turn ended, or the command that made it was
// killed.
func (s *Server) callResult(ctx context.Context, w http.ResponseWriter, req api.CallResult) {
	s.mu.Lock()
	t := s.busy[req.ConversationID]
	s.mu.Unlock()
	if t == nil || t.turnID != req.TurnID {
		refuse(ctx, w, api.CodeNoTurn, "no such turn is running")
		return
	}
	t.mu.Lock()
	wait := t.calls[req.CallID]
	t.mu.Unlock()
	if wait == nil {
		refuse(ctx, w, api.CodeNoCall, "no such call is waiting")
		return
	}
	select {
	case wait <- req:
		answer(w, struct{}{})
	default:
		refuse(ctx, w, api.CodeNoCall, "the call already has a result")
	}
}

// toolsSection returns the system prompt's section about the turn's tools,
// from prompts/tools.tmpl, which comes after the harness section. It
// depends only on the turn's tools, so it is the same on every turn of a
// conversation as long as the caller sends the same tools.
func toolsSection(sources []*opened) string {
	if len(sources) == 0 {
		return ""
	}
	type listed struct {
		Name  string
		Lines []string
	}
	var names []string
	var list []listed
	for _, o := range sources {
		names = append(names, "`"+o.name+"`")
		l := listed{Name: o.name}
		for _, t := range o.list {
			l.Lines = append(l.Lines, source.Line(t))
		}
		list = append(list, l)
	}
	background, paths := false, false
	for _, o := range sources {
		for _, t := range o.list {
			background = background || t.Background
			for _, f := range source.FieldsOf(t.InputSchema) {
				paths = paths || f.Format == api.WorkspacePath
			}
		}
	}
	cmd, tool, field := example(sources)
	return render("tools.tmpl", map[string]any{
		"Sources": list, "Names": strings.Join(names, ", "),
		"Cmd": cmd, "Tool": tool, "Field": field, "Background": background, "Paths": paths,
	})
}

// example picks a source, its first tool that has a required field, and
// that field, for the examples in the tools section.
func example(sources []*opened) (cmd, tool, field string) {
	cmd, tool, field = sources[0].name, "<tool>", "field"
	for _, o := range sources {
		for _, t := range o.list {
			for _, f := range source.FieldsOf(t.InputSchema) {
				if f.Required {
					return o.name, t.Name, f.Name
				}
			}
		}
	}
	if len(sources[0].list) > 0 {
		tool = sources[0].list[0].Name
	}
	return cmd, tool, field
}

// Messages the broker shows the model, through agent-tool.

func msgNoSource(name string) string {
	return fmt.Sprintf("no tool source %q in this conversation", name)
}

func msgNoTool(src, tool string) string {
	return fmt.Sprintf("%s has no tool %q; run %s to list its tools", src, tool, src)
}

// msgDeclined says that a person declined a call, so it did not run, and
// what to do instead of working around them.
func msgDeclined(src, tool, reason string) string {
	out := fmt.Sprintf("%s %s was declined: a person reviewed it and said no, so it did not run.", src, tool)
	if reason = strings.TrimSpace(reason); reason != "" {
		out += fmt.Sprintf(" Their reason: %q.", reason)
	}
	return out + " Do not run it again or do the same another way; tell the user it was declined."
}

// msgAwaiting says that a call waits for a person to decide on it: it has
// not run, it is not to be run again, and the decision comes later. The
// caller's output, such as the request's id, follows it.
func msgAwaiting(src, tool string, output json.RawMessage) string {
	out := fmt.Sprintf("%s %s is waiting for a person to approve it, so it has not run. Do not run it again or do the same another way; their decision will come to you as a message. Tell the user it is waiting for approval.", src, tool)
	if o := strings.TrimSpace(string(output)); o != "" && o != "null" {
		out += "\n" + o
	}
	return out
}

// msgCallPaused says that the turn paused while a call waited for its
// result: the caller may still do it.
func msgCallPaused(src, tool string) string {
	return fmt.Sprintf("%s %s has no result: the turn was paused before it came, so it may or may not have been done", src, tool)
}

// msgBackgroundEnded is the notice of a background call that got its
// result: what the command would have shown, the output or the error.
func msgBackgroundEnded(id, src, tool string, out outcome) string {
	if out.attached != "" {
		out.attached = "\n" + out.attached
	}
	switch {
	case out.status == http.StatusAccepted:
		return fmt.Sprintf("[background %s ended: %s %s]\n%s", id, src, tool, strings.TrimSpace(out.text))
	case out.status != http.StatusOK:
		return fmt.Sprintf("[background %s failed: %s %s]\n%s", id, src, tool, strings.TrimSpace(out.text))
	case out.pending:
		return fmt.Sprintf("[background %s ended: %s %s, accepted, not finished yet]\n%s%s", id, src, tool, strings.TrimSpace(string(out.output)), out.attached)
	case strings.TrimSpace(string(out.output)) == "":
		return fmt.Sprintf("[background %s ended: %s %s]\nok%s", id, src, tool, out.attached)
	}
	return fmt.Sprintf("[background %s ended: %s %s]\n%s%s", id, src, tool, strings.TrimSpace(string(out.output)), out.attached)
}

// msgBackgroundPaused is the notice of a background call a pause left
// without its result: the caller may still have done it.
func msgBackgroundPaused(id string) string {
	return fmt.Sprintf("[background %s has no result: the turn was paused before it came, so it may or may not have been done]", id)
}

func msgBadOutput(src, tool, problem string) string {
	return fmt.Sprintf("%s %s answered with a result that breaks its output schema, a fault in the tool rather than in your call: %s", src, tool, problem)
}
