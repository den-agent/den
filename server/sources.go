package server

import (
	"bytes"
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

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/source"
	"github.com/den-agent/den/telemetry"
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
// schemas: F-CALL-01. problem says what the caller sent wrong.
func openSources(list []api.Source) (out []*opened, problem string) {
	seen := map[string]bool{}
	for _, src := range list {
		// 1.
		switch {
		case !sourceName.MatchString(src.Name) || src.Name == "agent-tool": // E1 · R-CALL-06
			return nil, fmt.Sprintf("source %q: a source's name must be lowercase letters, digits and -, at most 32", src.Name)
		case seen[src.Name]: // E2
			return nil, fmt.Sprintf("two sources named %q", src.Name)
		case len(src.Tools) == 0: // E3
			return nil, fmt.Sprintf("source %q has no tools", src.Name)
		}
		seen[src.Name] = true
		// 2.
		for _, dir := range systemPath {
			if _, err := os.Stat(filepath.Join(dir, src.Name)); err == nil {
				return nil, fmt.Sprintf("source %q: the sandbox already has a command of that name (%s)", src.Name, dir) // E4
			}
		}
		// 3.
		o := &opened{name: src.Name, tools: map[string]tool{}}
		for _, t := range src.Tools {
			if !source.ValidName(t.Name) { // E5
				return nil, fmt.Sprintf("source %q, tool %q: a tool's name must be letters, digits, _, . and -, start with a letter, and not be help", src.Name, t.Name)
			}
			if _, dup := o.tools[t.Name]; dup { // E6
				return nil, fmt.Sprintf("source %q has two tools named %q", src.Name, t.Name)
			}
			tl, err := compileTool(t)
			if err != nil { // E7
				return nil, fmt.Sprintf("source %q, tool %q: %v", src.Name, t.Name, err)
			}
			o.tools[t.Name] = tl
			o.list = append(o.list, t)
		}
		out = append(out, o) // 4.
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
// result to say where its attachments are, and hiddenHeader what it
// prints to name the values the result hid.
const (
	attachedHeader = "Agent-Attached"
	hiddenHeader   = "Agent-Hidden"
)

// broker serves agent-tool on a unix socket, for one turn:
//
//	GET  /v1/sources/{source}               returns {"tools": [...]}
//	POST /v1/sources/{source}/tools/{tool}  takes the input, returns the result
//
// A result is JSON, with the header Agent-Pending: true when pending,
// Agent-Background with the call's id for a background call, and
// Agent-Hidden with the values it hid, and Agent-Attached with where its
// attachments are. An error is text/plain,
// which agent-tool prints for the model: 400 for a bad input, 404 for an
// unknown source or tool, 403 for a declined call, 202 for an awaiting
// one, 409 for one a pause ended, 502 for any other. Each call is a span,
// a child of the turn's.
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
	// subagents.
	agent     string
	subagents *subagents
	// secrets are the turn's, which a result's values are added to.
	secrets *turnSecrets
}

// printed records text that agent-tool prints for a call (R-GRD-01).
func (b *broker) printed(text string) {
	if b.turn != nil {
		b.turn.printed.add(text)
	}
}

// forAgent returns a copy of b whose calls name the subagent agentID.
func (b *broker) forAgent(agentID string) *broker {
	c := *b
	c.agent = agentID
	return &c
}

// maxInput is the largest input a call takes.
const maxInput = 8 << 20

// serve starts the broker on the socket at path, and returns what closes
// it. Its handlers run F-CALL-02's steps 4 to 7, F-CALL-04 and F-CALL-08.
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
	mux.HandleFunc("GET /v1/sources/{source}", listTools(find))
	mux.HandleFunc("POST /v1/sources/{source}/tools/{tool}", b.callTool(find))
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			b.log.Warn("tool broker", "error", err)
		}
	}()
	return func() { _ = srv.Close() }, nil
}

// listTools answers a source's tools, in the caller's order: F-CALL-08.
func listTools(find func(http.ResponseWriter, *http.Request) *opened) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		o := find(w, r)
		if o == nil {
			return // E2
		}
		// 2.
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"tools": o.list})
	}
}

// callTool runs a call: F-CALL-02's steps 4 to 7, or a background call,
// F-CALL-04.
func (b *broker) callTool(find func(http.ResponseWriter, *http.Request) *opened) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// F-CALL-02 4.
		o := find(w, r)
		if o == nil {
			return // F-CALL-02 E3
		}
		name := r.PathValue("tool")
		// What agent-tool prints of the call is the caller's or den's: a
		// guard check leaves it out (R-GRD-01).
		fail := func(text string, status int) {
			b.printed(text)
			http.Error(w, text, status)
		}
		t, ok := o.tools[name]
		if !ok { // F-CALL-02 E3
			fail(msgNoTool(o.name, name), http.StatusNotFound)
			return
		}
		// The span belongs to the turn: a background call's goes on after
		// the command's request.
		ctx, span := telemetry.Start(trace.ContextWithSpan(r.Context(), b.span), "call "+o.name+" "+name,
			telemetry.Source.String(o.name), semconv.GenAIToolName(name), telemetry.Background.Bool(t.Background))
		input, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxInput))
		if err != nil { // F-CALL-02 E4
			telemetry.Fail(span, err)
			span.End()
			fail(err.Error(), http.StatusBadRequest)
			return
		}
		in := strings.TrimSpace(string(input))
		if in == "" {
			in = "{}"
		}
		if problem := t.input.CheckInput(name, in); problem != "" { // F-CALL-02 E5
			telemetry.Fail(span, errors.New("the input breaks the tool's schema"))
			span.End()
			fail(problem, http.StatusBadRequest)
			return
		}
		// F-CALL-02 5.
		in, files, problem := b.takeFiles(ctx, t, in, r.Header.Get(cwdHeader))
		if problem != "" { // F-CALL-02 E6
			telemetry.Fail(span, errors.New("a file the input names cannot be given"))
			span.End()
			fail(problem, http.StatusBadRequest)
			return
		}
		if t.Background { // F-CALL-02 A1 · R-CALL-10
			id := b.background(span, o.name, t, in, files, r.Header.Get(toolCallHeader))
			// F-CALL-04 2.
			b.printed(fmt.Sprintf(source.NoteBackground, id))
			w.Header().Set("Agent-Background", id)
			w.WriteHeader(http.StatusOK)
			return
		}
		defer span.End()
		start := time.Now()
		// F-CALL-02 6.
		id, wait := b.send(ctx, o.name, name, json.RawMessage(in), files, r.Header.Get(toolCallHeader))
		res, err := b.wait(ctx, id, wait, b.turn.pausing)
		// F-CALL-02 7.
		out := b.outcome(ctx, o.name, t, res, err, time.Since(start))
		if out.status != http.StatusOK {
			fail(out.text, out.status)
			return
		}
		result := bytes.TrimRight(out.output, "\n")
		b.printed(string(result))
		switch {
		case out.pending:
			b.printed(fmt.Sprintf(source.NotePending, o.name, name))
		case len(result) == 0:
			b.printed(fmt.Sprintf(source.NoteDone, o.name, name))
		default:
		}
		b.printed(out.hidden)
		b.printed(out.attached)
		w.Header().Set("Content-Type", "application/json")
		if out.pending {
			w.Header().Set("Agent-Pending", "true")
		}
		if out.hidden != "" {
			w.Header().Set(hiddenHeader, url.PathEscape(out.hidden))
		}
		if out.attached != "" {
			w.Header().Set(attachedHeader, url.PathEscape(out.attached))
		}
		_, _ = w.Write(out.output)
	}
}

// background sends a background call, and waits for its result apart from
// the command that made it: F-CALL-04. It returns the call's id; span ends
// with the call.
func (b *broker) background(span trace.Span, src string, t tool, in string, files []callFile, toolCall string) string {
	// 1.
	bctx := trace.ContextWithSpan(context.WithoutCancel(b.ctx), span)
	id, wait := b.send(bctx, src, t.Name, json.RawMessage(in), files, toolCall)
	b.turn.startBackground(id, src+" "+t.Name)
	go func() {
		defer span.End()
		start := time.Now()
		// 3.
		res, werr := b.wait(b.ctx, id, wait, nil) // E1, E2: a pause does not end it; the turn's end does
		// 4.
		// A2 names the values a result hid after its output.
		out := b.outcome(bctx, src, t, res, werr, time.Since(start))
		notice := agent.Message{Role: agent.RoleUser, Notice: true, Content: msgBackgroundEnded(id, src, t.Name, out)}
		if src == api.MemorySource && t.Name == api.MemoryTool { // A1
			notice.MemoryChange = memoryChange(in, out)
		}
		b.turn.endBackground(id, notice) // 5.
	}()
	return id
}

// errToolFailed marks the span of a call whose tool returned an error.
var errToolFailed = errors.New("the tool returned an error")

// send hands a call to the caller, with ctx's trace context, and returns
// its ID and where its result comes: F-CALL-02's step 6. The files its
// input gives can be downloaded from the moment the caller sees the call.
// toolCall is the tool call whose command made it (R-CALL-16).
func (b *broker) send(ctx context.Context, src, tool string, input json.RawMessage, files []callFile, toolCall string) (id string, wait chan api.CallResult) {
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
	// 6.
	b.emit(api.EventCall, api.Call{ID: id, Source: src, Tool: tool, Input: input, Agent: b.agent, ToolCallID: toolCall, TraceContext: telemetry.Inject(ctx)})
	return id, wait
}

// wait waits for a call's result, for as long as the caller takes
// (F-CALL-02, R-CALL-02): ctx ends only when the command that made the
// call is killed or the turn ends. Once pausing is closed it waits no more
// and returns errPaused (R-CTL-05). It forgets the call and its files.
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
	case <-ctx.Done(): // E7
		return api.CallResult{}, ctx.Err()
	case <-pausing: // E8
		return api.CallResult{}, errPaused
	}
}

// errPaused is a call whose result had not come when the turn paused.
var errPaused = errors.New("the turn paused before the call's result came")

// outcome is what the model reads of a call's result: the output, or an
// error with the status agent-tool gets it with.
type outcome struct {
	output   []byte
	pending  bool
	status   int    // http.StatusOK, or the status of an error
	text     string // the error, when status is not OK
	hidden   string // the values the result hid, for the model
	attached string // where the result's attachments are, for the model
}

// outcome turns a call's result into what the model reads, F-CALL-02's
// step 7; it logs the call and marks its span.
func (b *broker) outcome(ctx context.Context, src string, t tool, res api.CallResult, err error, took time.Duration) outcome {
	span := trace.SpanFromContext(ctx)
	name, dur := t.Name, took.Round(time.Millisecond).String()
	// 7.
	switch {
	case errors.Is(err, errPaused): // E8, not a fault: the caller may still do it
		span.SetAttributes(telemetry.Paused.Bool(true))
		b.log.InfoContext(ctx, "tool", "source", src, "tool", name, "paused", true, "took", dur)
		return outcome{status: http.StatusConflict, text: msgCallPaused(src, name)}
	case err != nil: // E7: den's own words
		telemetry.Fail(span, err)
	case res.Declined != nil: // E10 · R-CALL-08, not a fault
		span.SetAttributes(telemetry.Declined.Bool(true))
		b.log.InfoContext(ctx, "tool", "source", src, "tool", name, "declined", true, "took", dur)
		return outcome{status: http.StatusForbidden, text: agent.Redact(msgDeclined(src, name, res.Declined.Reason))}
	case res.Awaiting: // E11 · R-CALL-07, not a fault
		span.SetAttributes(telemetry.Awaiting.Bool(true))
		b.log.InfoContext(ctx, "tool", "source", src, "tool", name, "awaiting", true, "took", dur)
		return outcome{status: http.StatusAccepted, text: agent.Redact(msgAwaiting(src, name, res.Output))}
	case res.Error != "": // E9 · R-CALL-11
		telemetry.Fail(span, errToolFailed)
		err = errors.New(res.Error)
	default:
	}
	if err != nil {
		msg := agent.Redact(err.Error())
		b.log.InfoContext(ctx, "tool", "source", src, "tool", name, "error", msg, "took", dur)
		return outcome{status: http.StatusBadGateway, text: msg}
	}
	// A3 · R-CALL-13: a pending result, or an empty one, has no body to check.
	if sch := t.output; sch != nil && !res.Pending && strings.TrimSpace(string(res.Output)) != "" {
		if problem := sch.CheckValue(string(res.Output)); problem != "" { // E12
			telemetry.Fail(span, errors.New("the result breaks the tool's output schema"))
			b.log.WarnContext(ctx, "tool", "source", src, "tool", name, "output_schema", problem, "took", dur)
			return outcome{status: http.StatusBadGateway, text: msgBadOutput(src, name, problem)}
		}
	}
	var hidden string
	if len(res.Secrets) > 0 { // A5 · R-SEC-04
		added, herr := b.hide(res.Secrets)
		if herr != nil { // E13
			telemetry.Fail(span, errors.New("the result's secrets cannot be hidden"))
			b.log.WarnContext(ctx, "tool", "source", src, "tool", name, "secrets", herr.Error(), "took", dur)
			return outcome{status: http.StatusBadGateway, text: msgBadSecrets(src, name, herr)}
		}
		hidden = msgResultHid(src, name, added) // "" when the turn hid each already
	}
	span.SetAttributes(telemetry.Pending.Bool(res.Pending))
	b.log.InfoContext(ctx, "tool", "source", src, "tool", name, "pending", res.Pending, "took", dur)
	return outcome{output: res.Output, pending: res.Pending, status: http.StatusOK, hidden: hidden, attached: b.attach(ctx, res.Attachments)}
}

// hide makes the values a result names secrets of the turn, as
// F-CALL-02's A5 says.
func (b *broker) hide(list []api.Secret) ([]string, error) {
	if b.secrets == nil {
		return nil, errNoSecretSandbox
	}
	return b.secrets.hide(list)
}

// attach fetches a result's attachments into the workspace, and returns
// what tells the model where they are: F-CALL-02 A4.
func (b *broker) attach(ctx context.Context, list []api.Attachment) string {
	if len(list) == 0 {
		return ""
	}
	// A4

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

// callResult takes a call's result from the caller: F-CALL-03.
func (s *Server) callResult(ctx context.Context, w http.ResponseWriter, req api.CallResult) {
	// 1.
	s.mu.Lock()
	t := s.busy[req.ConversationID] // 2.
	s.mu.Unlock()
	if t == nil || t.turnID != req.TurnID {
		refuse(ctx, w, api.CodeNoTurn, "no such turn is running") // E1
		return
	}
	t.mu.Lock()
	wait := t.calls[req.CallID]
	t.mu.Unlock()
	if wait == nil {
		refuse(ctx, w, api.CodeNoCall, "no such call is waiting") // E2 · R-CALL-02
		return
	}
	// 3.
	select {
	case wait <- req:
		answer(w, struct{}{})
	default:
		refuse(ctx, w, api.CodeNoCall, "the call already has a result") // E3
	}
}

// catalogBudget is how many bytes of tool lines a turn's tool list holds
// before it ends with a line that the sources are commands (R-CALL-15).
const catalogBudget = 16 << 10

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
	for _, o := range sources {
		names = append(names, "`"+o.name+"`")
	}
	// Types show their nested fields while the list stays within the
	// budget, then fewer levels (R-CALL-14). Results go first, down to
	// none: a call written from an input with hidden fields fails, and a
	// result is seen when the tool runs. Then inputs, down to their
	// top-level fields.
	var depths [][2]int
	for r := source.MaxTypeDepth; r >= 0; r-- {
		depths = append(depths, [2]int{source.MaxTypeDepth, r})
	}
	for i := source.MaxTypeDepth - 1; i > 0; i-- {
		depths = append(depths, [2]int{i, 0})
	}
	var list []listed
	size := 0
	for _, d := range depths {
		list, size = make([]listed, 0, len(sources)), 0
		for _, o := range sources {
			l := listed{Name: o.name}
			for _, t := range o.list {
				line := source.LineTo(t, d[0], d[1])
				l.Lines = append(l.Lines, line)
				size += len(line) + 3
			}
			list = append(list, l)
		}
		if size <= catalogBudget {
			break
		}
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
		"Remind": size > catalogBudget, // R-CALL-15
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
	if out.hidden != "" {
		out.attached = "\n" + out.hidden + out.attached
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

// msgResultHid is what agent-tool prints after a result that hid
// values the turn did not have (R-SEC-04): their marks, and the
// variables that hold them; "" for none.
func msgResultHid(src, tool string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	marks := make([]string, len(names))
	vars := make([]string, len(names))
	for i, n := range names {
		marks[i], vars[i] = "[hidden: "+n+"]", "`$"+n+"`"
	}
	return fmt.Sprintf("[%s %s hid values in its result: %s. Each value is in the environment variable of its name, for a command that needs it: %s. The write and edit tools expand no variable. Do not try to see a value, and send it only where the user's request needs it.]",
		src, tool, strings.Join(marks, ", "), strings.Join(vars, ", "))
}

// msgBadSecrets is the error of a call whose result named values den
// cannot hide: the command gets no output.
func msgBadSecrets(src, tool string, err error) string {
	return fmt.Sprintf("%s %s answered with values to hide that den cannot hide, a fault in the tool rather than in your call, so its result is not shown: %s", src, tool, err)
}

func msgBadOutput(src, tool, problem string) string {
	return fmt.Sprintf("%s %s answered with a result that breaks its output schema, a fault in the tool rather than in your call: %s", src, tool, problem)
}
