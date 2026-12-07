package server

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/harness"
	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/sandbox"
	"github.com/den-agent/harness/telemetry"
)

// The modes of Config.Subagent: what a subagent started with agent-run reads
// besides its task (experiment 0054).
const (
	SubagentTask    = "task"    // the task only
	SubagentRequest = "request" // the user's messages in the conversation, then the task
)

// The modes of Config.SubagentFork (experiment 0062): every agent-run
// forks, or agent-run --fork does.
const (
	SubagentForkAlways = "always"
	SubagentForkChoose = "choose"
)

// The events of a subagent, each with Agent set to its id: its start (Input
// is the task), each finished step (Messages, which are the subagent's and
// not the turn's: do not store them in the conversation), and its end
// (Output is its answer, Err why it stopped short).
const (
	EventSubagentStart = "subagent_start"
	EventSubagentStep  = "subagent_step"
	EventSubagentEnd   = "subagent_end"
)

// subagentDir is where a subagent's transcript is written in the workspace.
const subagentDir = ".agent/agents"

// maxSubagents is how many subagents of a turn run at once; more wait.
const maxSubagents = 4

// maxSaid is how many bytes of the user's messages a subagent reads in
// SubagentRequest mode, the newest kept.
const maxSaid = 16 << 10

// subagents runs a turn's subagents: each one an agent loop of its own, on a
// fresh history, in a sandbox of its own whose workspace is the turn's,
// read-only, with only the tools of the turn's sources that change
// nothing.
type subagents struct {
	s            *Server
	ctx          context.Context //nolint:containedctx // the turn's, which every subagent's ends with
	cancel       context.CancelFunc
	wg           sync.WaitGroup
	slots        chan struct{}
	turn         *running
	env          *turnSandbox
	history      []agent.Message // the turn's, for the user's messages and a fork
	instructions string
	model        agent.Model
	vision       bool
	window       int
	effort       string    // the turn's: a subagent thinks as its parent does
	sources      []*opened // the tools a subagent may call: ReadOnly, not Background
	skillList    []api.Skill
	plugins      []api.Plugin // the turn's, for its skills' lines and its context
	loader       *skillLoader
	base         sandbox.Config    // the turn's sandbox, before its sockets and commands
	secrets      map[string]string // the turn's, in base's environment, masked in what a subagent reads
	emit         func(event string, v any)
	log          *slog.Logger
	span         trace.Span // the turn's

	mu     sync.Mutex
	next   int
	usage  agent.Usage
	masked int                      // how many times a secret was masked in what the subagents read
	live   map[string]*liveSubagent // the subagents running, by id
	steps  []agent.Message          // what the turn's finished steps added, for a fork
	// ended are the notices of the subagents that ended, with their
	// answers, which the turn reads between steps (experiment 0072).
	ended []agent.Message
}

// hidden is how many times a secret was masked in what the turn's
// subagents read; 0 for a nil h.
func (h *subagents) hidden() int {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.masked
}

// stepped keeps what a step of the turn added, which a fork reads.
func (h *subagents) stepped(msgs []agent.Message) {
	h.mu.Lock()
	h.steps = append(h.steps, msgs...)
	h.mu.Unlock()
}

// forkHistory is what a fork reads before its task: the turn's history
// and the steps the turn has finished. The step that runs agent-run is
// not finished, so it is not in it.
func (h *subagents) forkHistory() []agent.Message {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Concat(h.history, h.steps)
}

// liveSubagent is a subagent while it runs: turn holds the steers agent-steer
// sends it, and its stop, which agent-stop calls.
type liveSubagent struct {
	task    string // the task's first line, for the notices
	turn    *running
	done    chan struct{} // closed once it has ended
	span    trace.Span    // set once it has started
	steers  int           // the messages agent-steer added
	stopped bool          // agent-stop ended it
}

// readOnlySources returns the sources with only their tools that change
// nothing and answer at once, leaving out a source with none.
func readOnlySources(list []*opened) []*opened {
	var out []*opened
	for _, o := range list {
		ro := &opened{name: o.name, tools: map[string]tool{}}
		for _, t := range o.list {
			if t.ReadOnly && !t.Background {
				ro.list = append(ro.list, t)
				ro.tools[t.Name] = o.tools[t.Name]
			}
		}
		if len(ro.list) > 0 {
			out = append(out, ro)
		}
	}
	return out
}

// stop ends every subagent still running and waits for them, so none
// writes to the workspace while it is saved.
func (h *subagents) stop() {
	h.cancel()
	h.wg.Wait()
}

// used returns the tokens the turn's subagents used.
func (h *subagents) used() agent.Usage {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.usage
}

// serve answers agent-run's POST /v1/agents: it starts a subagent on the
// task and answers with its id at once. The subagent runs on its own, as
// a job does: its answer comes to the turn as a notice when it ends, and
// the turn does not end while one runs (experiment 0072). agent-run
// does not wait, so a subagent cannot be lost with the command that
// started it (E0063, E0064-r3).
func (h *subagents) serve(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Task string `json:"task"`
		Fork bool   `json:"fork"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil || strings.TrimSpace(in.Task) == "" {
		http.Error(w, msgSubagentNoTask, http.StatusBadRequest)
		return
	}
	if in.Fork && h.s.cfg.SubagentFork == "" {
		http.Error(w, msgSubagentNoFork, http.StatusBadRequest)
		return
	}
	// A fork reads the turn as it was when agent-run ran.
	var prior []agent.Message
	if h.s.cfg.SubagentFork == SubagentForkAlways || in.Fork {
		prior = h.forkHistory()
	}
	task := strings.TrimSpace(in.Task)
	ctx, cancel := context.WithCancelCause(h.ctx)
	h.mu.Lock()
	h.next++
	id := "subagent-" + strconv.Itoa(h.next)
	lh := &liveSubagent{task: firstLine(task), turn: newRunning(id, nil, cancel), done: make(chan struct{})}
	h.live[id] = lh
	h.wg.Add(1)
	h.mu.Unlock()
	go func() {
		defer h.wg.Done()
		defer cancel(nil)
		ans := h.run(ctx, id, lh, task, prior)
		h.mu.Lock()
		if lh.stopped {
			ans.Error = msgSubagentStoppedByAgent
		}
		delete(h.live, id)
		h.ended = append(h.ended, agent.Message{Role: agent.RoleUser, Notice: true, Content: msgSubagentEnded(id, lh.task, ans)})
		h.mu.Unlock()
		close(lh.done)
		h.turn.poke()
	}()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(subagentStarted{ID: id})
}

// waiting says whether a subagent is still running.
func (h *subagents) waiting() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.live) > 0
}

// takeEnded returns the notices of the subagents that ended since the last
// call.
func (h *subagents) takeEnded() []agent.Message {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.ended
	h.ended = nil
	return out
}

// running returns a notice for each subagent still running, in the order
// they started.
func (h *subagents) running(msg func(id, task string) string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := slices.SortedFunc(maps.Keys(h.live), func(a, b string) int {
		return cmp.Compare(subagentNumber(a), subagentNumber(b))
	})
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, msg(id, h.live[id].task))
	}
	return out
}

func subagentNumber(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "subagent-"))
	return n
}

// firstLine is a task's first line, cut to 120 bytes, for a notice.
func firstLine(task string) string {
	l, _, more := strings.Cut(task, "\n")
	if len(l) > 120 {
		l = strings.ToValidUTF8(l[:120], "")
		more = true
	}
	if more {
		l += " ..."
	}
	return l
}

// subagentStarted is the first line of the answer to POST /v1/agents.
type subagentStarted struct {
	ID string `json:"id"`
}

// find returns the subagent running as id, or answers that none is.
func (h *subagents) find(w http.ResponseWriter, r *http.Request) *liveSubagent {
	id := r.PathValue("id")
	h.mu.Lock()
	lh := h.live[id]
	h.mu.Unlock()
	if lh == nil {
		http.Error(w, msgSubagentNotRunning(id), http.StatusNotFound)
		return nil
	}
	return lh
}

// steer answers agent-steer's POST /v1/agents/{id}/steer: the message is
// added to the subagent's history before its next model call, as a user's
// steer is to a turn's. A subagent that has answered and is closing takes
// none.
func (h *subagents) steer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil || strings.TrimSpace(in.Message) == "" {
		http.Error(w, msgSubagentNoMessage, http.StatusBadRequest)
		return
	}
	lh := h.find(w, r)
	if lh == nil {
		return
	}
	t := lh.turn
	t.mu.Lock()
	closed := t.closed
	if !closed {
		t.steers = append(t.steers, steer{msg: agent.User(strings.TrimSpace(in.Message))})
	}
	t.mu.Unlock()
	if closed {
		http.Error(w, msgSubagentNotRunning(r.PathValue("id")), http.StatusNotFound)
		return
	}
	t.poke()
	h.mu.Lock()
	lh.steers++
	if lh.span != nil {
		lh.span.AddEvent("steer")
	}
	h.mu.Unlock()
	w.WriteHeader(http.StatusOK)
}

// stopOne answers agent-stop's POST /v1/agents/{id}/stop: it ends the
// subagent and waits until it has, so its notice is there for the next
// step.
func (h *subagents) stopOne(w http.ResponseWriter, r *http.Request) {
	lh := h.find(w, r)
	if lh == nil {
		return
	}
	h.mu.Lock()
	lh.stopped = true
	if lh.span != nil {
		lh.span.AddEvent("stop")
	}
	h.mu.Unlock()
	lh.turn.stop(agent.ErrStopped)
	select {
	case <-lh.done:
	case <-r.Context().Done():
	}
	w.WriteHeader(http.StatusOK)
}

// subagentAnswer is how a subagent ended: its last text, and why it stopped
// if it did not finish.
type subagentAnswer struct {
	Answer string `json:"answer"`
	Stop   string `json:"stop,omitempty"`
	Error  string `json:"error,omitempty"`
}

// run runs one subagent on task, in a span that is the child of the turn's.
func (h *subagents) run(ctx context.Context, id string, lh *liveSubagent, task string, prior []agent.Message) (ans subagentAnswer) {
	fork := prior != nil
	ctx, span := telemetry.Start(trace.ContextWithSpan(ctx, h.span), "invoke_agent "+id, semconv.GenAIOperationNameInvokeAgent,
		semconv.GenAIAgentID(id), telemetry.Harness.String(harness.Version), telemetry.SubagentFork.Bool(fork))
	defer func() {
		h.mu.Lock()
		span.SetAttributes(telemetry.Stop.String(ans.Stop), telemetry.SubagentSteers.Int(lh.steers), telemetry.SubagentStopped.Bool(lh.stopped))
		h.mu.Unlock()
		if ans.Error != "" {
			telemetry.Fail(span, fmt.Errorf("%s", agent.Redact(ans.Error)))
		}
		span.End()
		h.emit(EventSubagentEnd, agent.Event{Type: EventSubagentEnd, Agent: id, Output: ans.Answer, Err: ans.Error})
	}()
	h.mu.Lock()
	lh.span = span
	h.mu.Unlock()
	h.emit(EventSubagentStart, agent.Event{Type: EventSubagentStart, Agent: id, Input: task})
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	case <-ctx.Done():
		return subagentAnswer{Error: context.Cause(ctx).Error()}
	}
	dir, err := h.workspace(ctx)
	if err != nil {
		return subagentAnswer{Error: err.Error()}
	}
	sb, closeAll, err := h.sandbox(ctx, id, dir)
	if err != nil {
		return subagentAnswer{Error: err.Error()}
	}
	defer closeAll()
	env := &turnSandbox{done: make(chan struct{}), dir: dir, sb: sb}
	close(env.done)
	tools := slices.DeleteFunc(sb.Tools(), func(t agent.Tool) bool {
		return t.Name != toolBash && (t.Name != toolView || !h.vision || !h.s.offers(toolView, true))
	})
	system := h.s.subagentSystem
	if h.vision && h.s.offers(toolView, true) {
		system = h.s.subagentSystemVision
	}
	a, err := agent.New(agent.Config{
		Model:        h.model,
		Instructions: strings.TrimSpace(h.instructions) + "\n\n" + system + section(toolsSection(h.sources)) + section(skillsSection(h.skillList, hasPluginSkill(h.skillList, h.plugins))) + section(contextSection(h.plugins)) + section(secretsSection(h.secrets)),
		Tools:        turnTools(tools, h.loader),
		Vision:       h.vision,
		CompactAt:    h.s.cfg.CompactAt,
		Window:       h.window,
		Effort:       h.effort,
		Harness:      harness.Version,
		Secrets:      h.secrets,
	})
	if err != nil {
		return subagentAnswer{Error: err.Error()}
	}
	var history []agent.Message
	switch {
	case fork:
		history = append(slices.Clip(prior), agent.User(msgSubagentFork(task)))
	case h.s.cfg.Subagent == SubagentRequest:
		history = []agent.Message{agent.User(msgSubagentTask(task, h.said()))}
	default:
		history = []agent.Message{agent.User(msgSubagentTask(task, nil))}
	}
	out, err := a.Run(ctx, agent.Turn{
		History: history,
		Between: between(lh.turn, env, nil, func(context.Context, []api.Attachment) []agent.Message { return nil }, func(context.Context, []api.Decision) []agent.Message { return nil }),
	}, func(e agent.Event) {
		if e.Type == agent.EventStep {
			h.emit(EventSubagentStep, agent.Event{Type: EventSubagentStep, Agent: id, Messages: e.Messages})
		}
	})
	h.mu.Lock()
	h.usage.Add(out.Usage)
	h.masked += out.Hidden
	h.mu.Unlock()
	span.SetAttributes(semconv.GenAIUsageInputTokens(out.Usage.InputTokens), semconv.GenAIUsageOutputTokens(out.Usage.OutputTokens))
	h.saveTranscript(dir, id, slices.Concat(history[len(prior):], out.Messages)) // a fork's from its task: the turn has the rest
	ans = subagentAnswer{Answer: lastText(out.Messages), Stop: out.Stop}
	if err != nil {
		ans.Error = err.Error()
	}
	return ans
}

// workspace waits for the turn's workspace.
func (h *subagents) workspace(ctx context.Context) (string, error) {
	if _, err := h.env.get(ctx); err != nil {
		return "", err
	}
	return h.env.dir, nil
}

// sandbox starts a subagent's sandbox on the turn's workspace, read-only,
// with a broker of its own that serves only h.sources and tags each call
// with the subagent's id. closeAll closes both and removes their files.
func (h *subagents) sandbox(ctx context.Context, id, dir string) (sb *sandbox.Sandbox, closeAll func(), err error) {
	var closers []func()
	closeAll = func() {
		for _, c := range slices.Backward(closers) {
			c()
		}
	}
	defer func() {
		if err != nil {
			closeAll()
			closeAll = nil
		}
	}()
	cfg := h.base
	cfg.Workspace, cfg.ReadOnlyWorkspace, cfg.Forwards, cfg.Commands = dir, true, nil, nil
	cfg.Env = maps.Clone(cfg.Env)
	for k := range packageEnv {
		delete(cfg.Env, k) // a subagent has no package proxy
	}
	if h.loader != nil {
		cfg.Mounts = append(slices.Clip(cfg.Mounts), sandbox.Mount{Host: h.loader.dir, Path: SkillDir})
	}
	sockets, err := os.MkdirTemp("", "agent-subagent-")
	if err != nil {
		return nil, nil, err
	}
	closers = append(closers, func() { _ = os.RemoveAll(sockets) })
	cfg.Sockets = sockets
	if len(h.sources) > 0 {
		files, ferr := os.MkdirTemp("", "agent-files-")
		if ferr != nil {
			return nil, nil, ferr
		}
		closers = append(closers, func() { _ = os.RemoveAll(files) })
		b := &broker{
			sources: h.sources, turn: h.turn, ctx: ctx, span: trace.SpanFromContext(ctx), emit: h.emit, log: h.log.With("agent", id),
			agent: id, filesDir: files, maxFileBytes: h.s.cfg.MaxCallFileBytes, origins: h.s.cfg.AttachmentOrigins,
			workspace: func(context.Context) (string, error) { return dir, nil },
		}
		c, berr := b.serve(filepath.Join(sockets, toolSocket))
		if berr != nil {
			return nil, nil, fmt.Errorf("tool broker: %w", berr)
		}
		closers = append(closers, c)
		cfg.Commands = map[string]string{}
		for _, o := range h.sources {
			cfg.Commands[o.name] = h.s.cfg.ToolCommand
		}
	}
	_, span := telemetry.Start(ctx, "start sandbox")
	sb, err = sandbox.Start(cfg)
	telemetry.End(span, err)
	if err != nil {
		return nil, nil, err
	}
	closers = append(closers, func() { _ = sb.Close() })
	return sb, closeAll, nil
}

// said returns what the user wrote in the conversation, oldest first:
// the history's user messages and the turn's steers, the newest kept
// within maxSaid.
func (h *subagents) said() []string {
	var all []string
	for _, m := range h.history {
		if m.Role == agent.RoleUser && !m.Notice && strings.TrimSpace(m.Content) != "" {
			all = append(all, strings.TrimSpace(m.Content))
		}
	}
	all = append(all, h.turn.steered()...)
	n, i := 0, len(all)
	for i > 0 && n+len(all[i-1]) <= maxSaid {
		i--
		n += len(all[i])
	}
	return all[i:]
}

// saveTranscript writes what a subagent read and did to the workspace, for
// the caller; the model is not told of it.
func (h *subagents) saveTranscript(dir, id string, msgs []agent.Message) {
	d := filepath.Join(dir, filepath.FromSlash(subagentDir))
	if err := os.MkdirAll(d, 0o755); err != nil {
		h.log.Warn("subagent transcript", "error", err)
		return
	}
	if err := os.WriteFile(filepath.Join(d, id+".md"), []byte(agent.RenderMessages(msgs)), 0o644); err != nil {
		h.log.Warn("subagent transcript", "error", err)
	}
}

// lastText is the text of the last assistant message that has any.
func lastText(msgs []agent.Message) string {
	for _, m := range slices.Backward(msgs) {
		if m.Role == agent.RoleAssistant && strings.TrimSpace(m.Content) != "" {
			return m.Content
		}
	}
	return ""
}

// msgSubagentFork is a fork's last user message, after the turn it was
// started from.
func msgSubagentFork(task string) string {
	return "The conversation above is the one you were started from, by the agent that worked in it. Your task:\n\n" + task
}

// msgSubagentTask is a subagent's first and only user message: its task, after
// what the user wrote, if it reads that.
func msgSubagentTask(task string, said []string) string {
	if len(said) == 0 {
		return task
	}
	var b strings.Builder
	b.WriteString("What the user wrote in this conversation, oldest first:\n")
	for _, s := range said {
		b.WriteString("\n<user>\n" + s + "\n</user>\n")
	}
	b.WriteString("\nYour task:\n\n" + task)
	return b.String()
}

// What the broker answers about a subagent that agent-run, agent-steer or
// agent-stop names.
const (
	msgSubagentNoTask         = "agent-run needs a task: agent-run '<task>', or the task on stdin"
	msgSubagentNoFork         = "agent-run has no --fork here: run it without, and give the subagent all it needs in the task"
	msgSubagentNoMessage      = "agent-steer needs a message: agent-steer <id> '<message>', or the message on stdin"
	msgSubagentStoppedByAgent = "agent-stop ended it"
)

// msgSubagentEnded is the notice of a subagent that ended: its answer, or
// why it stopped before it finished.
func msgSubagentEnded(id, task string, ans subagentAnswer) string {
	why := ans.Error
	if why == "" && ans.Stop != "" && ans.Stop != agent.StopDone {
		why = ans.Stop
	}
	text := strings.TrimSpace(ans.Answer)
	if text == "" {
		text = "(no answer)"
	}
	if why != "" {
		return fmt.Sprintf("[%s stopped before it finished, %s: %s]\n%s", id, agent.Redact(why), task, text)
	}
	return fmt.Sprintf("[%s ended: %s]\n%s", id, task, text)
}

// msgSubagentRunning is a subagent that has not ended yet.
func msgSubagentRunning(id, task string) string {
	return fmt.Sprintf("[%s is still running: %s]", id, task)
}

// msgSubagentPaused is a subagent a pause stops before it ended.
func msgSubagentPaused(id, task string) string {
	return fmt.Sprintf("[%s was stopped before it ended, because the turn was paused: %s]", id, task)
}

// msgSubagentNotRunning is the broker's answer to agent-steer or agent-stop
// for a subagent that is not running.
func msgSubagentNotRunning(id string) string {
	return fmt.Sprintf("no subagent %q is running: it has ended, or agent-run never printed that id", id)
}
