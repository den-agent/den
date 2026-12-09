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

	"github.com/den-agent/den"
	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/telemetry"
)

// The modes of Config.Subagent: what a subagent started with agent-run reads
// besides its task.
const (
	SubagentTask    = "task"    // the task only
	SubagentRequest = "request" // the user's messages in the conversation, then the task
)

// The modes of Config.SubagentFork: every agent-run forks, or agent-run
// --fork does.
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

// maxSubagents is how many subagents of a turn run at once (R-SUB-02).
const maxSubagents = 4

// maxSaid is how many bytes of the user's messages a subagent reads in
// SubagentRequest mode, the newest kept (R-SUB-05).
const maxSaid = 16 << 10

// maxSubagentRequest is the largest body agent-run or agent-steer sends.
const maxSubagentRequest = 1 << 20

// maxTaskLine is how much of a task's first line a notice shows (R-SUB-09).
const maxTaskLine = 120

// subagents runs a turn's subagents, each an agent loop of its own
// (R-SUB-01).
type subagents struct {
	s               *Server
	ctx             context.Context //nolint:containedctx // the turn's, which every subagent's ends with
	cancel          context.CancelFunc
	wg              sync.WaitGroup
	slots           chan struct{}
	turn            *running
	env             *turnSandbox
	history         []agent.Message // the turn's, for the user's messages and a fork
	instructions    string
	model           agent.Model
	vision          bool
	window          int
	effort          string    // the turn's: a subagent thinks as its parent does
	temperature     *float64  // the turn's, as effort
	maxOutputTokens int       // the turn's, as effort
	sources         []*opened // the tools a subagent may call: ReadOnly, not Background
	skillList       []api.Skill
	plugins         []api.Plugin // the turn's, for its skills' lines and its context
	loader          *skillLoader
	base            sandbox.Config // the turn's sandbox, before its sockets and commands
	secrets         *turnSecrets   // the turn's as they stand, which a subagent starts with and may add to
	guard           *guardTurn     // the turn's guard, which checks what a subagent reads too and may add secrets; nil for none
	emit            func(event string, v any)
	log             *slog.Logger
	span            trace.Span // the turn's

	mu     sync.Mutex
	next   int
	usage  agent.Usage
	masked int                      // how many times a secret was masked in what the subagents read
	live   map[string]*liveSubagent // the subagents running, by id
	steps  []agent.Message          // what the turn's finished steps added, for a fork
	ended  []agent.Message          // the notices of the subagents that ended, for the turn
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
// and the steps the turn has finished (R-SUB-05).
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

// ended is how a subagent ended once agent-stop may have stopped it:
// F-SUB-05's step 3.
func (lh *liveSubagent) ended(ans subagentAnswer) subagentAnswer {
	// 3.
	if lh.stopped && ans.Stop != agent.StopDone && ans.Error == "" {
		ans.Error = msgSubagentStoppedByAgent
	}
	// A2: it had answered before agent-stop came, so its answer stands.
	return ans
}

// readOnlySources returns the sources with only their tools that change
// nothing and answer at once, leaving out a source with none (R-SUB-01).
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

// stop ends every subagent still running and waits for them: F-SUB-06
// (R-SUB-08).
func (h *subagents) stop() {
	// 1.
	h.cancel()
	h.wg.Wait()
}

// used returns the tokens the turn's subagents used: F-SUB-06.
func (h *subagents) used() agent.Usage {
	// 2.
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.usage
}

// serve answers agent-run's POST /v1/agents: F-SUB-01 (R-SUB-03).
func (h *subagents) serve(w http.ResponseWriter, r *http.Request) {
	// 1.
	var in struct {
		Task string `json:"task"`
		Fork bool   `json:"fork"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSubagentRequest)).Decode(&in); err != nil || strings.TrimSpace(in.Task) == "" {
		http.Error(w, msgSubagentNoTask, http.StatusBadRequest) // E1
		return
	}
	if in.Fork && h.s.cfg.SubagentFork == "" {
		http.Error(w, msgSubagentNoFork, http.StatusBadRequest) // E2
		return
	}
	var prior []agent.Message
	if h.s.cfg.SubagentFork == SubagentForkAlways || in.Fork {
		prior = h.forkHistory() // A1
	}
	task := strings.TrimSpace(in.Task)
	// 2.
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
		// 4.
		h.mu.Lock()
		ans = lh.ended(ans)
		delete(h.live, id)
		// F-SUB-03 1.
		h.ended = append(h.ended, agent.Message{Role: agent.RoleUser, Notice: true, Content: msgSubagentEnded(id, lh.task, ans)})
		h.mu.Unlock()
		close(lh.done)
		h.turn.poke()
	}()
	// 3.
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(subagentStarted{ID: id})
}

// waiting says whether a subagent is still running, which the turn waits
// for once the model has answered: F-SUB-03 (R-SUB-04).
func (h *subagents) waiting() bool {
	// 3.
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.live) > 0
}

// takeEnded returns the notices of the subagents that ended since the last
// call: F-SUB-03.
func (h *subagents) takeEnded() []agent.Message {
	// 2.
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.ended
	h.ended = nil
	return out
}

// running returns a notice for each subagent still running, in the order
// they started: F-SUB-03's lines for a steer and a pause.
func (h *subagents) running(msg func(id, task string) string) []string {
	// A2, A3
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

// firstLine is a task's first line, for a notice (R-SUB-09).
func firstLine(task string) string {
	l, _, more := strings.Cut(task, "\n")
	if len(l) > maxTaskLine {
		l = strings.ToValidUTF8(l[:maxTaskLine], "")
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

// find returns the subagent running as id, or answers that none is:
// F-SUB-04's step 2 and F-SUB-05's step 1.
func (h *subagents) find(w http.ResponseWriter, r *http.Request) *liveSubagent {
	id := r.PathValue("id")
	h.mu.Lock()
	lh := h.live[id]
	h.mu.Unlock()
	if lh == nil {
		// F-SUB-04 E2, F-SUB-05 E1
		http.Error(w, msgSubagentNotRunning(id), http.StatusNotFound)
		return nil
	}
	return lh
}

// steer answers agent-steer's POST /v1/agents/{id}/steer: F-SUB-04.
func (h *subagents) steer(w http.ResponseWriter, r *http.Request) {
	// 1.
	var in struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSubagentRequest)).Decode(&in); err != nil || strings.TrimSpace(in.Message) == "" {
		http.Error(w, msgSubagentNoMessage, http.StatusBadRequest) // E1
		return
	}
	// 2.
	lh := h.find(w, r)
	if lh == nil {
		return
	}
	// 3.
	t := lh.turn
	t.mu.Lock()
	closed := t.closed
	if !closed {
		t.steers = append(t.steers, steer{msg: agent.User(strings.TrimSpace(in.Message))})
	}
	t.mu.Unlock()
	if closed {
		http.Error(w, msgSubagentNotRunning(r.PathValue("id")), http.StatusNotFound) // E3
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

// stopOne answers agent-stop's POST /v1/agents/{id}/stop: F-SUB-05.
func (h *subagents) stopOne(w http.ResponseWriter, r *http.Request) {
	// 1.
	lh := h.find(w, r)
	if lh == nil {
		return
	}
	// 2.
	h.mu.Lock()
	lh.stopped = true
	if lh.span != nil {
		lh.span.AddEvent("stop")
	}
	h.mu.Unlock()
	lh.turn.stop(agent.ErrStopped)
	// 3.
	select {
	case <-lh.done:
	case <-r.Context().Done(): // A1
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

// run runs one subagent on task: F-SUB-02.
func (h *subagents) run(ctx context.Context, id string, lh *liveSubagent, task string, prior []agent.Message) (ans subagentAnswer) {
	fork := prior != nil
	// 1.
	ctx, span := telemetry.Start(trace.ContextWithSpan(ctx, h.span), "invoke_agent "+id, semconv.GenAIOperationNameInvokeAgent,
		semconv.GenAIAgentID(id), telemetry.Harness.String(den.Version), telemetry.SubagentFork.Bool(fork))
	defer func() {
		h.mu.Lock()
		span.SetAttributes(telemetry.Stop.String(ans.Stop), telemetry.SubagentSteers.Int(lh.steers), telemetry.SubagentStopped.Bool(lh.stopped))
		h.mu.Unlock()
		if ans.Error != "" {
			telemetry.Fail(span, fmt.Errorf("%s", agent.Redact(ans.Error)))
		}
		span.End()
		h.emit(EventSubagentEnd, agent.Event{Type: EventSubagentEnd, Agent: id, Output: ans.Answer, Err: ans.Error}) // 9.
	}()
	h.mu.Lock()
	lh.span = span
	h.mu.Unlock()
	h.emit(EventSubagentStart, agent.Event{Type: EventSubagentStart, Agent: id, Input: task})
	// 2. · R-SUB-02
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	case <-ctx.Done():
		return subagentAnswer{Error: context.Cause(ctx).Error()} // E1
	}
	// 3.
	dir, err := h.workspace(ctx)
	if err != nil {
		return subagentAnswer{Error: err.Error()} // E2
	}
	// 4.
	secrets := h.secrets.all() // with those added so far
	sb, closeAll, err := h.sandbox(ctx, id, dir, secrets)
	if err != nil {
		return subagentAnswer{Error: err.Error()} // E3
	}
	defer closeAll()
	env := &turnSandbox{done: make(chan struct{}), dir: dir, sb: sb}
	close(env.done)
	// 5.
	tools := guarded(h.guard, slices.DeleteFunc(sandbox.ToolsOf(h.secrets.envOf(func(context.Context) (*sandbox.Sandbox, error) { return sb, nil })), func(t agent.Tool) bool {
		return t.Name != toolBash && (t.Name != toolView || !h.vision || !h.s.offers(toolView, true))
	}))
	system := h.s.subagentSystem
	if h.vision && h.s.offers(toolView, true) {
		system = h.s.subagentSystemVision // A3 · R-SUB-06
	}
	a, err := agent.New(agent.Config{
		Model:           h.model,
		Instructions:    strings.TrimSpace(h.instructions) + "\n\n" + system + section(toolsSection(h.sources)) + section(skillsSection(h.skillList, hasPluginSkill(h.skillList, h.plugins))) + section(contextSection(h.plugins)) + section(secretsSection(secrets)),
		Tools:           turnTools(tools, h.loader),
		Vision:          h.vision,
		CompactAt:       h.s.cfg.CompactAt,
		Window:          h.window,
		Effort:          h.effort,
		Temperature:     h.temperature,
		MaxOutputTokens: h.maxOutputTokens,
		Harness:         den.Version,
		Secrets:         secrets,
		SecretsNow:      h.secrets.all, // R-SEC-04
		Check:           h.guard.loopCheck(id, func() *sandbox.Sandbox { return sb }),
	})
	if err != nil {
		return subagentAnswer{Error: err.Error()} // E4
	}
	var history []agent.Message
	switch {
	case fork: // A2
		history = append(slices.Clip(prior), agent.User(msgSubagentFork(task)))
	case h.s.cfg.Subagent == SubagentRequest: // A1
		history = []agent.Message{agent.User(msgSubagentTask(task, h.said()))}
	default: // 6.
		history = []agent.Message{agent.User(msgSubagentTask(task, nil))}
	}
	// 7.
	out, err := a.Run(ctx, agent.Turn{
		History: history,
		// F-SUB-04 4.
		Between: between(lh.turn, env, nil, h.guard, func(context.Context, []api.Attachment) []agent.Message { return nil }, func(context.Context, []api.Decision) []agent.Message { return nil }),
	}, func(e agent.Event) {
		if e.Type == agent.EventStep {
			h.emit(EventSubagentStep, agent.Event{Type: EventSubagentStep, Agent: id, Messages: e.Messages})
		}
	})
	// 8.
	h.mu.Lock()
	h.usage.Add(out.Usage)
	h.masked += out.Hidden
	h.mu.Unlock()
	span.SetAttributes(semconv.GenAIUsageInputTokens(out.Usage.InputTokens), semconv.GenAIUsageOutputTokens(out.Usage.OutputTokens))
	h.saveTranscript(dir, id, slices.Concat(history[len(prior):], out.Messages))
	ans = subagentAnswer{Answer: lastText(out.Messages), Stop: out.Stop}
	if err != nil {
		ans.Error = err.Error() // E5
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

// sandbox starts a subagent's sandbox and its broker, F-SUB-02's step 4
// (R-SUB-01). closeAll closes both and removes their files.
func (h *subagents) sandbox(ctx context.Context, id, dir string, secrets map[string]string) (sb *sandbox.Sandbox, closeAll func(), err error) {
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
	if cfg.Env == nil && len(secrets) > 0 {
		cfg.Env = map[string]string{}
	}
	maps.Copy(cfg.Env, secrets)
	if h.loader != nil {
		cfg.Mounts = append(slices.Clip(cfg.Mounts), sandbox.Mount{Host: h.loader.dir, Path: SkillDir})
	}
	sockets, err := os.MkdirTemp("", "agent-subagent-")
	if err != nil {
		return nil, nil, err // E3
	}
	closers = append(closers, func() { _ = os.RemoveAll(sockets) })
	cfg.Sockets = sockets
	// A4: none of the sources has such a tool.
	if len(h.sources) > 0 {
		files, ferr := os.MkdirTemp("", "agent-files-")
		if ferr != nil {
			return nil, nil, ferr // E3
		}
		closers = append(closers, func() { _ = os.RemoveAll(files) })
		b := &broker{
			sources: h.sources, turn: h.turn, ctx: ctx, span: trace.SpanFromContext(ctx), emit: h.emit, log: h.log.With("agent", id),
			agent: id, filesDir: files, maxFileBytes: h.s.cfg.MaxCallFileBytes, origins: h.s.cfg.AttachmentOrigins,
			workspace: func(context.Context) (string, error) { return dir, nil },
			secrets:   h.secrets,
		}
		c, berr := b.serve(filepath.Join(sockets, toolSocket))
		if berr != nil {
			return nil, nil, fmt.Errorf("tool broker: %w", berr) // E3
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
		return nil, nil, err // E3
	}
	h.secrets.started(sb, secrets)
	closers = append(closers, func() { _ = sb.Close() })
	return sb, closeAll, nil
}

// said returns what the user wrote in the conversation, oldest first:
// the history's user messages and the turn's steers, the newest kept
// within maxSaid (R-SUB-05).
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

// saveTranscript writes what a subagent read and did to the workspace:
// F-SUB-02's step 8 (R-SUB-07).
func (h *subagents) saveTranscript(dir, id string, msgs []agent.Message) {
	d := filepath.Join(dir, filepath.FromSlash(subagentDir))
	if err := os.MkdirAll(d, 0o755); err != nil {
		h.log.Warn("subagent transcript", "error", err) // A5
		return
	}
	if err := os.WriteFile(filepath.Join(d, id+".md"), []byte(agent.RenderMessages(msgs)), 0o644); err != nil {
		h.log.Warn("subagent transcript", "error", err) // A5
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
// why it stopped before it finished. It is F-SUB-03's step 1.
func msgSubagentEnded(id, task string, ans subagentAnswer) string {
	why := ans.Error
	if why == "" && ans.Stop != "" && ans.Stop != agent.StopDone {
		why = ans.Stop
	}
	text := strings.TrimSpace(ans.Answer)
	if text == "" {
		text = "(no answer)"
	}
	if why != "" { // A1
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
