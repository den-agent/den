// Package server is den's turn service. The caller sends a turn to
// POST /invocations once per turn. For each turn the runtime restores the
// conversation's workspace, starts a sandbox, runs the agent loop and
// streams events back over SSE. It then kills the sandbox and saves the
// workspace. Nothing is kept in memory between turns.
package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/den"
	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/fetch"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/skills"
	"github.com/den-agent/den/telemetry"
	"github.com/den-agent/den/workspace"
)

// Workspaces keeps each conversation's workspace between turns, as the
// versions the turns name (api.Workspace). *workspace.Store is the
// production implementation.
type Workspaces interface {
	// Open returns the local directory of the conversation's workspace,
	// with the content of version from (empty if nil), and how it got it:
	// one of the api.Workspace* restore values.
	Open(ctx context.Context, conversation string, from *workspace.Version) (dir, restored string, err error)
	// Save stores the workspace as version to, and returns its size. By
	// the time Save is called, nothing is running in it anymore.
	Save(ctx context.Context, conversation string, to workspace.Version) (int64, error)
	// Release gives back a workspace that Open returned, at the turn's
	// end, after Save if there is one. Its local copy may then be
	// removed to make room.
	Release(ctx context.Context, conversation string) error
}

var _ Workspaces = (*workspace.Store)(nil)

// Config configures a Server.
type Config struct {
	// Model is used for turns that do not name a model. NewModel, if set,
	// builds the model for a turn that names its own model or gateway key.
	// That lets the caller send a separate gateway key per user, so that
	// key's budget applies.
	Model    agent.Model
	NewModel func(model, key string) agent.Model
	// Vision says Model sees images, so a turn that names no model is
	// offered view. A turn that names its model says it itself
	// (api.TurnRequest.Vision).
	Vision bool
	// CompactAt is the request size, in tokens, at which a turn compacts
	// its history: the model writes a summary, and the next requests start
	// from it (agent.Config.CompactAt). 0 means never. Window is Model's
	// context window in tokens, which caps it; a turn that names its model
	// gives its own (api.TurnRequest.ContextWindow).
	CompactAt      int
	Window         int
	Store          Workspaces
	WorkspaceLimit int64          // the store's MaxSize, stated in the harness section; 0 means 1GB
	Sandbox        sandbox.Config // template for every turn's sandbox: Env, ReadOnly, Cgroup, Limits, MaxInline

	// ToolCommand is the path of agent-tool in the sandbox, which each of
	// a turn's tool sources runs as. "" means DefaultToolCommand.
	ToolCommand string
	// PackageProxy is the host:port of a git-pkgs/proxy, which serves npm,
	// PyPI and Go modules from one address and holds back versions newer
	// than its cooldown. The sandbox reaches it at 127.0.0.1:4873, which
	// must be its base_url (R-RUN-03). "" means no package installs.
	PackageProxy string
	// Egress lets a turn reach hosts on the internet, those it allows
	// (api.TurnRequest.Egress), through a proxy in the runtime. Without it,
	// a turn that asks for egress is refused. EgressDial, if set, dials
	// every host the proxy lets through, for tests; nil means the
	// internet's public addresses.
	Egress     bool
	EgressDial func(ctx context.Context, host string, port int) (net.Conn, error)
	// Fetch says the sandbox has fetch on its PATH (cmd/fetch, in the
	// image), which gets a web page as Markdown; the harness section names
	// it on a turn with egress.
	Fetch bool
	// Skills keeps the bundles of the skills the model loads, fetched from
	// URLs the caller gives. If it is nil, turns cannot use skills. MaxCatalogBytes
	// is how many bytes the skills' catalog may take in the system prompt,
	// one line per skill; 0 means 8KB. A turn whose skills take more is
	// refused with api.CodeBadRequest.
	Skills          *skills.Store
	MaxCatalogBytes int
	// MaxCallFileBytes is how many bytes the files one call gives a
	// caller's tool may take (api.WorkspacePath), and the files the caller
	// attaches to one turn or one call result (api.Attachment); 0 means
	// 64MB.
	MaxCallFileBytes int64
	// AttachmentOrigins are where attachments may be fetched from, as
	// skills.Store.Origins are for bundles. With none, a turn or a call
	// result that attaches a file is refused.
	AttachmentOrigins []string
	// WorkspaceOrigins are where a turn's workspace may be fetched from
	// and saved to (api.Workspace). With none, a turn that names a
	// version is refused.
	WorkspaceOrigins []string
	// MaxMemoryBytes is how many bytes the newest user message's memory
	// notes may take, one line each; 0 means 4KB. A turn whose notes take
	// more is refused with api.CodeBadRequest: choosing which notes to send
	// is the caller's.
	MaxMemoryBytes int
	// Tools are the sandbox's tools a turn offers, by name: bash, and
	// optionally write, edit and view. nil means all four. Every model
	// gets the same ones; view is offered only to a model that sees images.
	Tools []string
	// Subagent lets a turn that asks for subagents (api.TurnRequest's
	// Subagents) have agent-run, which starts a subagent with a fresh
	// context: SubagentTask, where it reads the task only, or
	// SubagentRequest, where it also reads what the user wrote. "" refuses
	// such a turn. SubagentFork offers forks, which read the turn's
	// history and finished steps, then the task: SubagentForkAlways makes
	// every agent-run a fork, SubagentForkChoose adds agent-run --fork; ""
	// offers none. Subagents run on a turn's subagents.model, or else
	// SubagentModel, or else the turn's model; only the turn's model is
	// taken to see images.
	Subagent      string
	SubagentFork  string
	SubagentModel agent.Model

	MaxTurns    int           // turns running at once; 0 means 16. One more is refused with api.CodeUnavailable.
	MaxDeadline time.Duration // the longest a turn may run; 0 means 60 minutes
	Log         *slog.Logger
}

// packageProxyPort is the port the sandbox reaches the package proxy on,
// and packageEnv points pip, npm and go at it.
const packageProxyPort = 4873

// packageDialTimeout is how long the tunnel waits to reach the package
// proxy.
const packageDialTimeout = 10 * time.Second

var packageEnv = map[string]string{
	"npm_config_registry": "http://127.0.0.1:4873/npm/",
	"PIP_INDEX_URL":       "http://127.0.0.1:4873/pypi/simple/",
	"PIP_TRUSTED_HOST":    "127.0.0.1",
	"GOPROXY":             "http://127.0.0.1:4873/go",
}

const packageSocket = "packages.sock"

// Server is the runtime's HTTP handler.
type Server struct {
	cfg                  Config
	system, systemVision string // the harness section, without view and with it
	// subagentSystem and subagentSystemVision are a subagent's harness section.
	subagentSystem, subagentSystemVision string
	mux                                  *http.ServeMux
	slots                                chan struct{}

	mu       sync.Mutex
	busy     map[string]*running // conversations with a turn running
	draining bool                // Drain was called: no new turns
	turns    sync.WaitGroup      // the turns in busy
}

// running is a turn in progress: the state its controls change
// (F-CTL-01) and its Between reads (F-CTL-02).
type running struct {
	turnID  string
	stop    context.CancelCauseFunc
	wake    chan struct{} // receives when a control comes, for a turn that waits for a job
	compact bool          // the turn only compacts: it takes no steer or pause
	aside   bool          // the turn only asks aside: it takes no steer or pause

	// skills are the turn's, which a steer's chosen skills must be among;
	// leftOut are those left out, by name, once known.
	skills  []api.Skill
	leftOut map[string]string

	mu      sync.Mutex
	steers  []steer
	pause   bool
	pausing chan struct{}                  // closed once a pause comes: a call held for its result then ends (R-CTL-05)
	closed  bool                           // the turn is ending and accepts no more controls
	calls   map[string]chan api.CallResult // the calls waiting for their result, by ID
	nextID  int
	// background are the background calls still waiting for their result,
	// by ID; ended are the notices of those that got it (R-CTL-06).
	background map[string]string // the call's source and tool
	ended      []agent.Message
	// printed is what agent-tool printed of the turn's calls, on a turn
	// with a guard; nil otherwise.
	printed *printed

	// files are the files each waiting call's input gives the caller, by
	// call and file ID, kept until the call has a result.
	files    map[string]map[string]callFile
	nextFile int
	// said are the steers the turn took, for a subagent that reads what the
	// user wrote.
	said []string
	// ask answers a question asked aside, once the turn's agent is built.
	ask func(ctx context.Context, question string) api.AsideAnswer
}

// steered returns the text of the steers the turn took.
func (t *running) steered() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.said)
}

// steer is a steer that waits for the next model call: the user's
// message, and the files they attached to it.
type steer struct {
	msg         agent.Message // none when its Content is empty: a steer of decisions only
	attachments []api.Attachment
	decisions   []api.Decision
}

func newRunning(turnID string, refs []api.Skill, stop context.CancelCauseFunc) *running {
	return &running{turnID: turnID, skills: refs, stop: stop, wake: make(chan struct{}, 1), pausing: make(chan struct{}), calls: map[string]chan api.CallResult{}, background: map[string]string{}, files: map[string]map[string]callFile{}}
}

// setPause marks the turn to pause; t.mu is held. It is F-CTL-01's A1.
func (t *running) setPause() {
	if !t.pause { // R-CTL-05
		t.pause = true
		close(t.pausing)
	}
}

// startBackground records a background call the turn waits for, by its
// source and tool.
func (t *running) startBackground(id, call string) {
	t.mu.Lock()
	t.background[id] = call
	t.mu.Unlock()
}

// endBackground keeps a background call's notice for after the answer
// (R-CTL-06), and wakes a turn that waits for it.
func (t *running) endBackground(id string, notice agent.Message) {
	t.mu.Lock()
	if _, ok := t.background[id]; ok {
		delete(t.background, id)
		t.ended = append(t.ended, notice)
	}
	t.mu.Unlock()
	t.poke()
}

// backgroundWaiting says whether a background call has no result yet.
func (t *running) backgroundWaiting() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.background) > 0
}

// runningBackground returns a notice for each background call still
// waiting for its result.
func (t *running) runningBackground() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	ids := slices.Sorted(maps.Keys(t.background))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, msgBackgroundRunning(id, t.background[id]))
	}
	return out
}

// takeEnded returns the notices of the background calls that ended.
func (t *running) takeEnded() []agent.Message {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.ended
	t.ended = nil
	return out
}

// pausedBackground returns a notice for each background call a pause
// leaves without its result, and forgets them.
func (t *running) pausedBackground() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	ids := slices.Sorted(maps.Keys(t.background))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, msgBackgroundPaused(id))
		delete(t.background, id)
	}
	return out
}

// take returns the steers that arrived since the last call and whether to
// pause, F-CTL-02's step 3. If closing is set and no steer is waiting, the
// turn closes in the same step.
func (t *running) take(closing bool) ([]steer, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	add := t.steers
	t.steers = nil
	for _, st := range add {
		if c := strings.TrimSpace(st.msg.Content); c != "" {
			t.said = append(t.said, c)
		}
	}
	if closing && len(add) == 0 { // A5 · R-CTL-04
		t.closed = true
	}
	return add, t.pause
}

// poke wakes a turn that waits for a job, to read a control.
func (t *running) poke() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// between is a turn's agent.Turn.Between, F-CTL-02: the steers and
// pauses of its controls (t, which is nil in tests that need none), and
// the notices of the jobs, background calls and subagents (subs) that
// ended, a job's marked for g, the turn's guard (nil for none), to
// check. A steer's attachments are fetched with attachments, and its
// decisions worded with decided.
func between(t *running, env *turnSandbox, subs *subagents, g *guardTurn, attachments func(context.Context, []api.Attachment) []agent.Message, decided func(context.Context, []api.Decision) []agent.Message) func(ctx context.Context, answered bool) ([]agent.Message, bool) {
	var wake chan struct{}
	if t != nil {
		wake = t.wake
	}
	return func(ctx context.Context, answered bool) ([]agent.Message, bool) {
		for {
			// 1.
			sb := env.started()
			// Read before Ended: a job that ends in between leaves its
			// notice for the next round, and Changed set.
			waiting := sb != nil && sb.Waiting()
			if t != nil && t.backgroundWaiting() {
				waiting = true
			}
			subsWaiting := subs != nil && subs.waiting()
			if subsWaiting {
				waiting = true
			}
			var notices []agent.Message
			note := func(texts ...string) {
				for _, n := range texts {
					notices = append(notices, agent.Message{Role: agent.RoleUser, Content: n, Notice: true})
				}
			}
			// 2.
			if sb != nil {
				notices = append(notices, unchecked(g, noticesOf(sb.Ended()))...) // R-GRD-01
			}
			if t != nil && answered { // A1 · R-CTL-06
				notices = append(notices, t.takeEnded()...)
			}
			if subs != nil && (!answered || !subsWaiting) { // R-CTL-06
				// F-SUB-03 2, F-SUB-03 3
				notices = append(notices, subs.takeEnded()...)
			}
			// 3.
			var steers []steer
			pause := false
			if t != nil {
				steers, pause = t.take(answered && !waiting && len(notices) == 0)
			}
			// A2
			if len(steers) > 0 && !pause && sb != nil {
				note(sb.Running(ctx)...) // no output on a turn with a guard (R-GRD-01)
			}
			if len(steers) > 0 && !pause && subs != nil {
				// F-SUB-03 A2
				notices = append(notices, subs.takeEnded()...)
				note(subs.running(msgSubagentRunning)...)
			}
			// A3
			if pause && subs != nil {
				// F-SUB-03 A3
				note(subs.running(msgSubagentPaused)...)
			}
			if pause && sb != nil {
				note(sb.Paused()...)
			}
			if pause && t != nil {
				notices = append(notices, t.takeEnded()...)
				note(t.pausedBackground()...) // F-CALL-04 E1
			}
			// 4.
			add := make([]agent.Message, 0, 2*len(steers)+len(notices))
			for i := range steers {
				if steers[i].msg.Content != "" { // F-CTL-01 A3 when it is empty
					add = append(add, steers[i].msg)
					add = append(add, attachments(ctx, steers[i].attachments)...) // F-ATT-01 A1
				}
				add = append(add, decided(ctx, steers[i].decisions)...) // F-CALL-07 2
			}
			add = append(add, notices...)
			// 5.
			if !answered || len(add) > 0 || pause || !waiting {
				return add, pause
			}
			// A4
			var changed <-chan struct{} // nil, which never fires, without a sandbox
			if sb != nil {
				changed = sb.Changed()
			}
			select {
			case <-changed:
			case <-wake:
			case <-ctx.Done():
				return nil, false // E1
			}
		}
	}
}

// close closes the turn to controls once its loop has returned.
func (t *running) close() {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
}

// New checks cfg, fills in defaults and returns a Server: F-RUN-01's
// step 7.
func New(cfg Config) (*Server, error) {
	if (cfg.Model == nil && cfg.NewModel == nil) || cfg.Store == nil {
		return nil, errors.New("server: Model or NewModel, and Store, are required") // E6
	}
	if cfg.MaxTurns <= 0 {
		cfg.MaxTurns = 16
	}
	if cfg.MaxDeadline <= 0 {
		cfg.MaxDeadline = 60 * time.Minute
	}
	if cfg.WorkspaceLimit <= 0 {
		cfg.WorkspaceLimit = 1 << 30
	}
	if cfg.Sandbox.MaxInline <= 0 {
		return nil, errors.New("server: Sandbox.MaxInline is required") // E6
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Tools == nil {
		cfg.Tools = []string{toolBash, "write", "edit", toolView}
	}
	if !slices.Contains(cfg.Tools, "bash") || slices.ContainsFunc(cfg.Tools, func(n string) bool { return n != "bash" && n != "write" && n != "edit" && n != toolView }) {
		return nil, fmt.Errorf("server: tools %v: want bash, and optionally write, edit and view", cfg.Tools) // E6
	}
	if cfg.MaxCatalogBytes <= 0 {
		cfg.MaxCatalogBytes = 8 << 10
	}
	if cfg.MaxCallFileBytes <= 0 {
		cfg.MaxCallFileBytes = 64 << 20
	}
	if cfg.MaxMemoryBytes <= 0 {
		cfg.MaxMemoryBytes = 4 << 10
	}
	if cfg.ToolCommand == "" {
		cfg.ToolCommand = DefaultToolCommand
	}
	if cfg.Subagent != "" && cfg.Subagent != SubagentTask && cfg.Subagent != SubagentRequest {
		return nil, fmt.Errorf("server: subagent %q: want %q, %q or none", cfg.Subagent, SubagentTask, SubagentRequest) // E6
	}
	switch { // E6
	case cfg.SubagentFork != "" && cfg.SubagentFork != SubagentForkAlways && cfg.SubagentFork != SubagentForkChoose:
		return nil, fmt.Errorf("server: subagent fork %q: want %q, %q or none", cfg.SubagentFork, SubagentForkAlways, SubagentForkChoose)
	case cfg.SubagentFork != "" && cfg.Subagent == "":
		return nil, errors.New("server: subagent fork needs subagent set")
	default:
	}
	s := &Server{cfg: cfg, slots: make(chan struct{}, cfg.MaxTurns), busy: map[string]*running{}}
	env := map[string]string{}
	maps.Copy(env, cfg.Sandbox.Env)
	var forwards []sandbox.Forward
	// F-RUN-04 A1 without a package proxy.
	if cfg.PackageProxy != "" {
		// F-RUN-04 1.
		forwards = append(forwards, sandbox.Forward{Port: packageProxyPort, Socket: packageSocket})
		maps.Copy(env, packageEnv)
	}
	env[toolSocketEnv] = sandbox.SocketDir + "/" + toolSocket
	s.cfg.Sandbox.Env, s.cfg.Sandbox.Forwards = env, forwards
	s.mux = s.routes()
	s.system, s.systemVision = harnessSection(&s.cfg, false, true, nil, false), harnessSection(&s.cfg, true, true, nil, false)
	s.subagentSystem, s.subagentSystemVision = subagentSection(&s.cfg, false), subagentSection(&s.cfg, true)
	return s, nil
}

// ServeHTTP serves den's API (see package api), and /healthz for a
// cluster's probes. Each POST /invocations is a span, the child of the
// caller's when it sends a traceparent; the probes and /ping are not.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// routes are den's endpoints; the probes are F-RUN-03.
func (s *Server) routes() *http.ServeMux {
	// 1.
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }) // 2.
	mux.HandleFunc("GET /ping", s.ping)
	mux.Handle("POST /invocations", telemetry.Handler("POST /invocations", http.HandlerFunc(s.invoke)))
	return mux
}

// ConversationID is the form a conversation's ID must have: it names the
// workspace's directory and object.
var ConversationID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// maxBody is the largest invocation den reads.
const maxBody = 64 << 20

// invoke serves POST /invocations: an Invocation. A turn is F-TURN-01.
func (s *Server) invoke(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// 1.
	var inv api.Invocation
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&inv); err != nil {
		// E1
		refuse(ctx, w, api.CodeBadRequest, "body: "+err.Error())
		return
	}
	set := 0
	for _, ok := range []bool{inv.Turn != nil, inv.Control != nil, inv.CallResult != nil, inv.CallFile != nil} {
		if ok {
			set++
		}
	}
	var conversation, kind string
	switch {
	case inv.Turn != nil:
		conversation, kind = inv.Turn.ConversationID, "turn"
	case inv.Control != nil:
		conversation, kind = inv.Control.ConversationID, "control"
	case inv.CallResult != nil:
		conversation, kind = inv.CallResult.ConversationID, "call_result"
	case inv.CallFile != nil:
		conversation, kind = inv.CallFile.ConversationID, "call_file"
	default:
	}
	trace.SpanFromContext(ctx).SetAttributes(telemetry.Invocation.String(kind), semconv.GenAIConversationID(conversation))
	switch session := r.Header.Get(api.SessionHeader); {
	case set != 1: // E1
		refuse(ctx, w, api.CodeBadRequest, "set exactly one of turn, control, call_result and call_file")
	case session != "" && session != conversation: // E1
		refuse(ctx, w, api.CodeBadRequest, "the "+api.SessionHeader+" header names another conversation than the body")
	case inv.Turn != nil:
		s.turn(w, r, *inv.Turn)
	case inv.Control != nil:
		s.control(ctx, w, *inv.Control)
	case inv.CallFile != nil:
		s.callFileServe(ctx, w, *inv.CallFile)
	default:
		s.callResult(ctx, w, *inv.CallResult)
	}
}

// ping serves GET /ping: F-RUN-03's step 2.
func (s *Server) ping(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	busy := len(s.busy) > 0
	s.mu.Unlock()
	status := "Healthy"
	if busy { // A1
		status = "HealthyBusy"
	}
	answer(w, api.Ping{Status: status})
}

// control pauses, stops, steers or asks aside of the turn running in a
// conversation: F-CTL-01. An aside takes its first two steps too.
func (s *Server) control(ctx context.Context, w http.ResponseWriter, req api.ControlRequest) {
	// 1.
	switch {
	case !slices.Contains([]string{api.ActionPause, api.ActionStop, api.ActionSteer, api.ActionAside}, req.Action): // E1
		refuse(ctx, w, api.CodeBadRequest, fmt.Sprintf("action %q: want pause, stop, steer or aside", req.Action))
		return
	// F-CTL-03 1.
	case req.Action == api.ActionAside && strings.TrimSpace(req.Content) == "": // F-CTL-03 E1
		refuse(ctx, w, api.CodeBadRequest, "the question is empty")
		return
	case req.Action == api.ActionSteer && strings.TrimSpace(req.Content) == "" && len(req.Decisions) == 0: // E2
		refuse(ctx, w, api.CodeBadRequest, "content is empty")
		return
	case req.Action == api.ActionSteer && strings.TrimSpace(req.Content) == "" && len(req.Attachments) > 0: // E2
		refuse(ctx, w, api.CodeBadRequest, "attachments with no content: a steer's files are the user's, with what they wrote")
		return
	case req.Action == api.ActionSteer && (len(req.Attachments) > 0 || len(req.Decisions) > 0):
		trace.SpanFromContext(ctx).SetAttributes(telemetry.Attachments.Int(len(req.Attachments)), telemetry.Decisions.Int(len(req.Decisions)))
		if problem := cmp.Or(checkAttachments(s.cfg.AttachmentOrigins, req.Attachments), checkDecisions(s.cfg.AttachmentOrigins, req.Decisions)); problem != "" {
			refuse(ctx, w, api.CodeBadRequest, problem) // E3
			return
		}
	default:
	}
	// 2. · R-CTL-01
	// F-CTL-03 2.
	s.mu.Lock()
	t := s.busy[req.ConversationID]
	s.mu.Unlock()
	if t == nil || t.turnID != req.TurnID {
		// F-CTL-03 E2
		refuse(ctx, w, api.CodeNoTurn, "no such turn is running") // E4
		return
	}
	// 3.
	t.mu.Lock()
	closed, ask := t.closed, t.ask
	var problem string
	switch {
	case closed:
	case t.compact && req.Action != api.ActionStop: // E6
		problem = "a turn that compacts takes no " + req.Action
	case t.aside && req.Action != api.ActionStop: // E6
		problem = "a turn that asks aside takes no " + req.Action
	case req.Action == api.ActionAside:
	case req.Action == api.ActionPause: // A1
		t.setPause()
	case req.Action == api.ActionSteer:
		// E7
		if problem = cmp.Or(chosenProblem(req.Skills, t.skills), chosenLeftOut(req.Skills, t.leftOut)); problem == "" {
			t.steers = append(t.steers, steer{
				msg:         agent.Message{Role: agent.RoleUser, Content: strings.TrimSpace(req.Content), Context: req.Context, Skills: req.Skills, Meta: req.Meta},
				attachments: req.Attachments,
				decisions:   req.Decisions,
			})
		}
	default: // a stop is sent once t.mu is free
	}
	t.mu.Unlock()
	if problem != "" {
		refuse(ctx, w, api.CodeBadRequest, problem)
		return
	}
	if closed {
		refuse(ctx, w, api.CodeNoTurn, "the turn is ending") // E5 · R-CTL-04
		return
	}
	if req.Action == api.ActionAside {
		if ask == nil {
			refuse(ctx, w, api.CodeUnavailable, "the turn has not started its loop yet: ask again in a moment") // F-CTL-03 E3
			return
		}
		answer(w, ask(ctx, req.Content)) // F-CTL-03 3.
		return
	}
	if req.Action == api.ActionStop { // A2
		t.stop(agent.ErrStopped)
	}
	// 4.
	t.poke()
	answer(w, struct{}{})
}

// refuse answers with a refusal, and marks ctx's span with it (R-TURN-01).
func refuse(ctx context.Context, w http.ResponseWriter, code, msg string) {
	refused(ctx, code, msg)
	answer(w, api.Error{Error: msg, Code: code})
}

// refused marks ctx's span as refused with code.
func refused(ctx context.Context, code, msg string) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(telemetry.Refusal.String(code))
	span.SetStatus(codes.Error, msg)
}

// answer answers with v as JSON.
func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// keepalive is how often a turn's stream gets a comment line; tests set it.
var keepalive = 15 * time.Second

// saveTimeout is how long saving a turn's workspace may take, after the
// turn's own deadline.
const saveTimeout = 5 * time.Minute

// turn runs a turn in a span of its own, from its checks to its result:
// F-TURN-01.
func (s *Server) turn(w http.ResponseWriter, r *http.Request, req api.TurnRequest) {
	ctx, span := telemetry.Start(r.Context(), "invoke_agent", semconv.GenAIOperationNameInvokeAgent,
		semconv.GenAIConversationID(req.ConversationID), telemetry.TurnID.String(req.TurnID), telemetry.Harness.String(den.Version),
		telemetry.Skills.Int(len(req.Skills)), telemetry.Plugins.Int(len(req.Plugins)), telemetry.Sources.Int(len(req.Sources)))
	defer span.End()
	if n := pluginContextBytes(req.Plugins); n > 0 {
		span.SetAttributes(telemetry.PluginContext.Int(n))
	}
	// 2.
	refs := append(slices.Clip(req.Skills), pluginSkills(req.Plugins)...)
	notes := newestMemory(req.History)
	chosen := newestChosen(req.History)
	span.SetAttributes(telemetry.Memory.Int(len(notes)), telemetry.ChosenSkills.Int(len(chosen)))
	if req.Model != "" {
		span.SetAttributes(semconv.GenAIRequestModel(req.Model))
	}
	skillProblem := cmp.Or(s.checkPlugins(req.Plugins, req.Skills, req.Sources), s.checkSkills(refs, req.Sources), chosenProblem(chosen, refs))
	withMemory, sourceProblem := withMemoryTool(req.Sources, req.MemoryTool)
	egressProblem := cmp.Or(s.checkEgress(req.Egress, req.Sources), checkSecrets(req.Secrets), checkGuard(req.Guard, req.Sources))
	if len(req.Secrets) > 0 {
		span.SetAttributes(telemetry.Secrets.Int(len(req.Secrets)))
	}
	workspaceProblem := checkWorkspace(s.cfg.WorkspaceOrigins, req.Workspace)
	if req.Egress != nil {
		span.SetAttributes(telemetry.EgressHosts.Int(len(req.Egress.Hosts)))
	}
	var sources []*opened
	if sourceProblem == "" {
		sources, sourceProblem = openSources(withMemory)
	}
	memProblem := memoryProblem(notes, s.cfg.MaxMemoryBytes)
	var attachProblem string
	if len(req.Attachments) > 0 {
		span.SetAttributes(telemetry.Attachments.Int(len(req.Attachments)))
		attachProblem = checkAttachments(s.cfg.AttachmentOrigins, req.Attachments)
	}
	if len(req.Decisions) > 0 {
		span.SetAttributes(telemetry.Decisions.Int(len(req.Decisions)))
		attachProblem = cmp.Or(attachProblem, checkDecisions(s.cfg.AttachmentOrigins, req.Decisions))
	}
	switch {
	// E2
	case !ConversationID.MatchString(req.ConversationID):
		refuse(ctx, w, api.CodeBadRequest, "conversation_id must be 1 to 128 letters, digits, _ or -")
		return
	case strings.TrimSpace(req.Instructions) == "":
		refuse(ctx, w, api.CodeBadRequest, "instructions are empty")
		return
	// E3
	case len(req.History) == 0:
		refuse(ctx, w, api.CodeBadRequest, "history is empty")
		return
	// A2
	case req.Compact != nil && req.History[len(req.History)-1].Compaction != nil:
		refuse(ctx, w, api.CodeBadRequest, "nothing to compact: the history ends with a compaction")
		return
	case req.Compact != nil && len(req.Attachments) > 0:
		refuse(ctx, w, api.CodeBadRequest, "a turn that compacts takes no attachments")
		return
	case req.Compact != nil && len(req.Decisions) > 0:
		refuse(ctx, w, api.CodeBadRequest, "a turn that compacts takes no decisions")
		return
	case req.Compact != nil && len(req.Compact.Focus) > api.MaxCompactFocus:
		refuse(ctx, w, api.CodeBadRequest, fmt.Sprintf("the compaction's focus is %d bytes, more than %d", len(req.Compact.Focus), api.MaxCompactFocus))
		return
	// A7
	case req.Aside != nil && strings.TrimSpace(req.Aside.Question) == "":
		refuse(ctx, w, api.CodeBadRequest, "the aside's question is empty")
		return
	case req.Aside != nil && (req.Compact != nil || len(req.Attachments) > 0 || len(req.Decisions) > 0):
		refuse(ctx, w, api.CodeBadRequest, "a turn that asks aside takes no compact, attachments or decisions")
		return
	case req.Aside != nil && !endsAnswered(req.History):
		refuse(ctx, w, api.CodeBadRequest, "history ends with an assistant's tool calls, which want their results first")
		return
	// A1
	case req.Compact == nil && len(req.Decisions) > 0 && !endsAnswered(req.History):
		refuse(ctx, w, api.CodeBadRequest, "history ends with an assistant's tool calls, which want their results first")
		return
	// E3
	case req.Compact == nil && req.Aside == nil && len(req.Decisions) == 0 && !endsTurn(req.History):
		refuse(ctx, w, api.CodeBadRequest, fmt.Sprintf("history ends with a %s message; want user or tool", req.History[len(req.History)-1].Role))
		return
	// E2
	case sourceProblem != "":
		refuse(ctx, w, api.CodeBadRequest, sourceProblem)
		return
	case skillProblem != "":
		refuse(ctx, w, api.CodeBadRequest, skillProblem)
		return
	case memProblem != "":
		refuse(ctx, w, api.CodeBadRequest, memProblem)
		return
	case attachProblem != "":
		refuse(ctx, w, api.CodeBadRequest, attachProblem)
		return
	case egressProblem != "":
		refuse(ctx, w, api.CodeBadRequest, egressProblem)
		return
	case workspaceProblem != "":
		refuse(ctx, w, api.CodeBadRequest, workspaceProblem)
		return
	case req.Effort != "" && !slices.Contains(api.Efforts, req.Effort):
		refuse(ctx, w, api.CodeBadRequest, fmt.Sprintf("effort %q is none of %s", req.Effort, strings.Join(api.Efforts, ", ")))
		return
	case req.Temperature != nil && (*req.Temperature < 0 || *req.Temperature > api.MaxTemperature || math.IsNaN(*req.Temperature)):
		refuse(ctx, w, api.CodeBadRequest, fmt.Sprintf("temperature %v is not between 0 and %v", *req.Temperature, api.MaxTemperature))
		return
	case req.MaxOutputTokens < 0:
		refuse(ctx, w, api.CodeBadRequest, fmt.Sprintf("max_output_tokens %d is negative", req.MaxOutputTokens))
		return
	// E4
	case s.cfg.Model == nil && req.Model == "":
		refuse(ctx, w, api.CodeBadRequest, "model is empty, and the runtime has no default")
		return
	case req.Subagents != nil && s.cfg.Subagent == "":
		refuse(ctx, w, api.CodeBadRequest, "subagents: this runtime has no subagents")
		return
	case s.cfg.NewModel == nil && (req.Model != "" || req.ModelKey != "" || req.Subagents != nil && req.Subagents.Model != ""):
		refuse(ctx, w, api.CodeBadRequest, "this runtime takes no model, model_key or subagents.model from the turn")
		return
	}
	deadline := time.Now().Add(s.cfg.MaxDeadline)
	if !req.Deadline.IsZero() && req.Deadline.Before(deadline) {
		deadline = req.Deadline
	}
	// 3.
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		// E5
		refuse(ctx, w, api.CodeUnavailable, "too many turns running")
		return
	}
	dctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	ctx, stop := context.WithCancelCause(dctx)
	defer stop(nil)
	t := newRunning(req.TurnID, refs, stop)
	t.compact, t.aside = req.Compact != nil, req.Aside != nil
	if code, msg := s.lock(req.ConversationID, t); code != "" {
		refuse(ctx, w, code, msg)
		return
	}
	defer s.unlock(req.ConversationID)
	log := s.cfg.Log.With("conversation", req.ConversationID)
	// 4.
	skillList, leftOut := s.keepRunnable(ctx, log, refs)
	t.mu.Lock()
	t.leftOut = leftOut
	t.mu.Unlock()
	if problem := cmp.Or(chosenLeftOut(chosen, leftOut), overBudget(skillList, s.cfg.MaxCatalogBytes)); problem != "" {
		refuse(ctx, w, api.CodeBadRequest, problem) // E8
		return
	}

	// 5.
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	var wmu sync.Mutex // send and the keepalive both write
	ended := false     // the handler has returned: w is not to be used
	write := func(format string, args ...any) {
		wmu.Lock()
		defer wmu.Unlock()
		if ended {
			return
		}
		_, _ = fmt.Fprintf(w, format, args...) // a client that left ends the turn through ctx
		if flusher != nil {
			flusher.Flush()
		}
	}
	send := func(event string, v any) {
		data, _ := json.Marshal(v)
		write("event: %s\ndata: %s\n\n", event, data)
	}
	quiet := make(chan struct{})
	every := keepalive // read here, where the handler's end orders it before a test that sets it
	go func() {
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				write(": keepalive\n\n")
			case <-quiet:
				return
			}
		}
	}()
	defer func() {
		close(quiet)
		wmu.Lock()
		ended = true
		wmu.Unlock()
	}()
	start := time.Now()
	res := s.run(ctx, log, req, sources, skillList, t, send)
	res.SkillErrors = mergeErrors(leftOut, res.SkillErrors)
	t.close()
	if res.Messages == nil {
		res.Messages = []agent.Message{}
	}
	// 11.
	log.InfoContext(ctx, "turn", "stop", res.Stop, "error", res.Error, "workspace_error", res.WorkspaceError,
		"messages", len(res.Messages), "input_tokens", res.Usage.InputTokens, "cached_tokens", res.Usage.CachedTokens,
		"cache_write_tokens", res.Usage.CacheWriteTokens, "output_tokens", res.Usage.OutputTokens, "took", time.Since(start).Round(time.Millisecond).String())
	span.SetAttributes(telemetry.Stop.String(res.Stop),
		semconv.GenAIUsageInputTokens(res.Usage.InputTokens), semconv.GenAIUsageCacheReadInputTokens(res.Usage.CachedTokens),
		semconv.GenAIUsageCacheCreationInputTokens(res.Usage.CacheWriteTokens), semconv.GenAIUsageOutputTokens(res.Usage.OutputTokens))
	telemetry.Fail(span, turnError(res))
	send(api.EventResult, res)
}

// endsTurn says whether history ends as a turn's must, unless it only
// compacts: with a user message or tool results.
func endsTurn(history []agent.Message) bool {
	r := history[len(history)-1].Role
	return r == agent.RoleUser || r == agent.RoleTool
}

// turnError is what went wrong in a turn, for its span: the error that
// ended it, or else the workspace that was not saved.
func turnError(res api.TurnResult) error {
	switch {
	case res.Error != "":
		return errors.New(agent.Redact(res.Error))
	case res.WorkspaceError != "":
		return errors.New("workspace not saved: " + agent.Redact(res.WorkspaceError))
	default:
		return nil
	}
}

// lock makes t the running turn of a conversation, or returns the code
// and error of why it can't be. It is F-TURN-01's step 3.
func (s *Server) lock(id string, t *running) (code, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.draining:
		return api.CodeUnavailable, "the runtime is shutting down" // E6
	case s.busy[id] != nil:
		return api.CodeBusy, "a turn is already running in this conversation" // E7
	default:
	}
	s.busy[id] = t
	s.turns.Add(1)
	return "", ""
}

func (s *Server) unlock(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, id)
	s.turns.Done()
}

// Drain refuses new turns with api.CodeUnavailable and waits for the
// running ones to end. If ctx ends first, it pauses them: each one stops
// once its running tool calls finish, saves its workspace and sends its
// result with stop "paused", which the caller can resume on another
// runtime. Drain returns when every turn has ended, so its handler has
// sent the result; then [http.Server.Shutdown] can close the connections.
// It is F-RUN-02's steps 2 and 3.
func (s *Server) Drain(ctx context.Context) {
	// 2.
	s.mu.Lock()
	s.draining = true
	s.mu.Unlock()
	// 3.
	done := make(chan struct{})
	go func() { s.turns.Wait(); close(done) }()
	select {
	case <-done:
		return
	case <-ctx.Done():
	}
	// A1 · R-RUN-02
	s.mu.Lock()
	for _, t := range s.busy {
		t.mu.Lock()
		t.setPause()
		t.mu.Unlock()
		t.poke()
	}
	s.mu.Unlock()
	<-done
}

// run runs a turn, F-TURN-01's steps 6 to 10, and sends its events with
// send. t is nil in tests that need no controls.
func (s *Server) run(ctx context.Context, log *slog.Logger, req api.TurnRequest, sources []*opened, skillList []api.Skill, t *running, send func(event string, v any)) (res api.TurnResult) {
	// 6.
	sockets, err := os.MkdirTemp("", "agent-turn-")
	if err != nil {
		return api.TurnResult{Error: err.Error()} // E9
	}
	defer func() { _ = os.RemoveAll(sockets) }()
	var closers []func()
	defer func() {
		for _, c := range closers {
			c()
		}
	}()
	cfg := s.cfg.Sandbox
	secrets := secretValues(req.Secrets)
	if secrets != nil { // F-SEC-01 2.
		cfg.Env = maps.Clone(cfg.Env)
		if cfg.Env == nil {
			cfg.Env = map[string]string{}
		}
		maps.Copy(cfg.Env, secrets)
	}
	cfg.NoProgress = req.Guard != nil // R-GRD-01
	base := cfg                       // a subagent's sandbox starts from it, without the turn's sockets and commands
	var b *broker
	var h *subagents
	if t != nil && req.Subagents != nil {
		hctx, cancel := context.WithCancel(ctx)
		defer cancel()
		h = &subagents{
			s: s, ctx: hctx, cancel: cancel, slots: make(chan struct{}, maxSubagents), turn: t, live: map[string]*liveSubagent{}, history: req.History,
			instructions: req.Instructions, sources: readOnlySources(sources), skillList: skillList, plugins: req.Plugins, base: base,
			emit: send, log: log, span: trace.SpanFromContext(ctx),
		}
	}
	asks := req.Egress != nil && req.Egress.Ask
	if t != nil && (len(sources) > 0 || len(skillList) > 0 || asks || h != nil || req.Guard != nil) {
		b = &broker{sources: sources, turn: t, ctx: ctx, span: trace.SpanFromContext(ctx), emit: send, log: log, maxFileBytes: s.cfg.MaxCallFileBytes, origins: s.cfg.AttachmentOrigins, subagents: h}
	}
	var started atomic.Pointer[turnSandbox] // the proxy asks it what runs, and hidden values are added to it
	hidden := newTurnSecrets(secrets, log)
	if h != nil {
		h.secrets = hidden
	}
	if b != nil {
		b.secrets = hidden
	}
	var gd *guardTurn
	if req.Guard != nil && b != nil {
		t.printed = &printed{}
		gd = newGuardTurn(b, hidden, log)
		defer func() {
			checks, withheld := gd.counts()
			trace.SpanFromContext(ctx).SetAttributes(telemetry.GuardChecks.Int(checks), telemetry.GuardWithheld.Int(withheld))
		}()
		if h != nil {
			h.guard = gd
		}
	}
	secretsNow := hidden.all // with those a guard's answer or a source's result added
	if len(sources) > 0 || h != nil {
		// Apart from the sockets, which the sandbox sees.
		files, ferr := os.MkdirTemp("", "agent-files-")
		if ferr != nil {
			return api.TurnResult{Error: ferr.Error()} // E9
		}
		defer func() { _ = os.RemoveAll(files) }()
		if b == nil { // a test without a caller: serve says so
			b = &broker{sources: sources, ctx: ctx, span: trace.SpanFromContext(ctx), emit: send, log: log, maxFileBytes: s.cfg.MaxCallFileBytes, origins: s.cfg.AttachmentOrigins, secrets: hidden}
		}
		b.filesDir = files
		c, berr := b.serve(filepath.Join(sockets, toolSocket))
		if berr != nil {
			return api.TurnResult{Error: "tool broker: " + berr.Error()} // E9
		}
		closers = append(closers, c)
		cfg.Commands = maps.Clone(cfg.Commands)
		if cfg.Commands == nil {
			cfg.Commands = map[string]string{}
		}
		for _, o := range sources {
			cfg.Commands[o.name] = s.cfg.ToolCommand
		}
		if h != nil {
			for _, c := range subagentCommands {
				cfg.Commands[c] = s.cfg.ToolCommand
			}
		}
	}
	if s.cfg.PackageProxy != "" {
		c, eerr := tunnel(filepath.Join(sockets, packageSocket), s.cfg.PackageProxy, log.With("egress", "packages"))
		if eerr != nil {
			return api.TurnResult{Error: "package proxy: " + eerr.Error()} // E9
		}
		closers = append(closers, c)
	}

	cfg.Sockets = sockets
	var eg *egressTurn
	if req.Egress != nil {
		eg = newEgressTurn(req.Egress, func() []string { return secretNames(secretsNow()) }, b, func() []string {
			if env := started.Load(); env != nil {
				if sb := env.started(); sb != nil {
					return sb.Commands()
				}
			}
			return nil
		}, log)
		c, eerr := eg.serve(ctx, sockets, s.cfg.EgressDial)
		if eerr != nil {
			return api.TurnResult{Error: "egress proxy: " + eerr.Error()} // E9
		}
		closers = append(closers, c)
		defer func() { res.Egress = eg.used() }()
		cfg = sandboxConfig(cfg)
	}
	var loader *skillLoader
	if len(skillList) > 0 {
		// Mounted read-only: a skill placed in it after the sandbox started
		// is in the sandbox at once.
		dir, derr := s.cfg.Skills.TurnDir()
		if derr != nil {
			return api.TurnResult{Error: "skills: " + derr.Error()} // E9
		}
		defer func() { _ = os.RemoveAll(dir) }()
		cfg.Mounts = append(slices.Clip(cfg.Mounts), sandbox.Mount{Host: dir, Path: SkillDir})
		loader = &skillLoader{
			store: s.cfg.Skills, refs: map[string]api.Skill{}, plugins: map[string]*pluginLoad{}, dir: dir, b: b, missing: s.missing, log: log,
			loads: map[string]*skillLoad{}, failed: map[string]string{},
		}
		for _, r := range skillList {
			loader.refs[r.Name] = r
		}
		for _, p := range req.Plugins {
			loader.plugins[p.Name] = &pluginLoad{ref: p}
			cfg.Path = append(slices.Clip(cfg.Path), pluginBin(p.Name))
		}
		defer func() { res.SkillErrors = loader.skillErrors() }()
	}
	ctx, fail := context.WithCancelCause(ctx)
	defer fail(nil)
	var from *api.WorkspaceVersion
	if req.Workspace != nil {
		from = req.Workspace.From
	}
	// 7.
	prepare := func(dir string) error { // A3
		vision := s.cfg.Vision
		if req.Model != "" {
			vision = req.Vision
		}
		return writeTranscripts(dir, req.History, vision)
	}
	var env *turnSandbox
	if req.Aside != nil {
		env = &turnSandbox{done: make(chan struct{}), err: errNoSandbox} // A7
		close(env.done)
	} else {
		env = s.startSandbox(ctx, log, req.ConversationID, version(from), prepare, cfg, fail)
	}
	started.Store(env)
	get := env.get
	if loader != nil && req.Aside == nil {
		// A4
		preloaded := make(chan struct{})
		go func() { defer close(preloaded); loader.preload(ctx, req.History) }()
		get = func(ctx context.Context) (*sandbox.Sandbox, error) {
			select {
			case <-preloaded:
			case <-ctx.Done():
				return nil, context.Cause(ctx)
			}
			return env.get(ctx)
		}
	}
	if b != nil {
		b.workspace = func(ctx context.Context) (string, error) {
			if _, gerr := env.get(ctx); gerr != nil {
				return "", gerr
			}
			return env.dir, nil
		}
	}
	defer func() {
		// 10.
		<-env.done
		if env.sb != nil {
			if cerr := env.sb.Close(); cerr != nil {
				log.WarnContext(ctx, "close sandbox", "error", cerr)
			}
		}
		if h != nil {
			h.stop() // F-SUB-06 1: no subagent writes to the workspace while it is saved
		}
		if !env.restored {
			return
		}
		defer func() {
			if rerr := s.cfg.Store.Release(context.WithoutCancel(ctx), req.ConversationID); rerr != nil {
				log.WarnContext(ctx, "workspace", "release", rerr)
			}
		}()
		res.Workspace = &api.WorkspaceResult{Restored: env.how}
		if req.Workspace == nil || req.Workspace.To == nil {
			return // A6
		}
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
		defer cancel()
		to := req.Workspace.To
		if merr := maskSaved(env.dir, agent.NewMasker(secretsNow())); merr != nil { // F-SEC-01 5.
			log.WarnContext(ctx, "workspace", "mask saved output", merr) // F-SEC-01 E2
		}
		if n, serr := s.cfg.Store.Save(saveCtx, req.ConversationID, *version(to)); serr != nil {
			res.WorkspaceError = serr.Error() // E11
		} else {
			res.Workspace.Version, res.Workspace.Bytes = to.Version, n
		}
	}()

	// 8.
	model, vision, window := s.cfg.Model, s.cfg.Vision, s.cfg.Window
	// A5
	if req.Model != "" || req.ModelKey != "" {
		model = s.cfg.NewModel(req.Model, req.ModelKey)
	}
	if req.Model != "" {
		vision, window = req.Vision, req.ContextWindow
	}
	tools := guarded(gd, slices.DeleteFunc(sandbox.ToolsOf(hidden.envOf(get)), func(t agent.Tool) bool { return !s.offers(t.Name, vision) }))
	if h != nil {
		h.env, h.loader, h.model, h.vision, h.window = env, loader, model, vision, window
		h.effort, h.temperature, h.maxOutputTokens = req.Effort, req.Temperature, req.MaxOutputTokens
		switch {
		case req.Subagents.Model != "":
			h.model, h.vision, h.window = s.cfg.NewModel(req.Subagents.Model, req.ModelKey), false, 0
		case s.cfg.SubagentModel != nil:
			h.model, h.vision, h.window = s.cfg.SubagentModel, false, 0
		default:
		}
	}
	a, err := agent.New(agent.Config{
		Model:           model,
		Instructions:    s.systemPrompt(req.Instructions, sources, skillList, req.Plugins, vision, req.Workspace != nil && req.Workspace.To != nil, req.Egress, h != nil) + section(secretsSection(secrets)),
		Tools:           turnTools(withEgressLines(tools, eg), loader),
		Vision:          vision,
		CompactAt:       s.cfg.CompactAt,
		Window:          window,
		Effort:          req.Effort,
		Temperature:     req.Temperature,
		MaxOutputTokens: req.MaxOutputTokens,
		Harness:         den.Version,
		Secrets:         secrets,    // F-SEC-01 4.
		SecretsNow:      secretsNow, // R-SEC-04
		Check:           gd.loopCheck("", env.started),
	})
	if err != nil {
		return api.TurnResult{Error: err.Error()}
	}
	if req.Aside != nil {
		// A7 · F-CTL-03 4, 5.
		text, used, aerr := a.Aside(ctx, req.History, req.Aside.Question, nil)
		res = api.TurnResult{Messages: []agent.Message{}, Aside: text, Usage: used, Stop: agent.StopDone}
		if stop := agent.StopOf(ctx); stop != "" {
			res.Stop = stop
		} else if aerr != nil {
			res.Error = aerr.Error()
		}
		return res
	}
	attachments := attacher(env, s.cfg.AttachmentOrigins, s.cfg.MaxCallFileBytes)
	decided := decider(env, s.cfg.AttachmentOrigins, s.cfg.MaxCallFileBytes)
	live := &agent.Live{}
	running := stillRunning(t, env, h)
	if t != nil {
		t.mu.Lock()
		t.ask = asker(a, live, req.History, env, running)
		t.mu.Unlock()
	}
	turn := agent.Turn{
		Live:       live,
		History:    req.History,
		Between:    withEgressNotices(withAttachments(withDecisions(between(t, env, h, gd, attachments, decided), decided, req.Decisions), attachments, req.Attachments), eg),
		Transcript: transcript(env),
		Running:    running,
	}
	if req.Compact != nil {
		turn.Compact, turn.Focus = true, req.Compact.Focus
	}
	// 9.
	out, err := a.Run(ctx, turn, func(e agent.Event) {
		if h != nil && e.Type == agent.EventStep {
			h.stepped(e.Messages) // for a fork
		}
		send(e.Type, e)
	})
	if h != nil {
		h.stop()                // F-SUB-06 1: only a turn that did not end done leaves one running
		out.Usage.Add(h.used()) // F-SUB-06 2
	}
	res = api.TurnResult{Messages: out.Messages, Usage: out.Usage, Stop: out.Stop}
	if hidden := out.Hidden + h.hidden(); hidden > 0 { // F-SEC-02 5.
		trace.SpanFromContext(ctx).SetAttributes(telemetry.SecretsHidden.Int(hidden))
	}
	if errors.Is(context.Cause(ctx), errStart) {
		<-env.done
		res.Error = env.err.Error() // E10
	} else if err != nil {
		res.Error = err.Error()
	}
	return res
}

// turnTools are the sandbox's tools the turn offers, and the skill tool
// for a turn with skills.
func turnTools(tools []agent.Tool, loader *skillLoader) []agent.Tool {
	if loader == nil {
		return tools
	}
	return append(tools, loader.tool())
}

// mergeErrors returns the skills left out before the turn and those that
// failed to load in it, by name.
func mergeErrors(leftOut, failed map[string]string) map[string]string {
	if len(leftOut) == 0 {
		return failed
	}
	out := maps.Clone(leftOut)
	maps.Copy(out, failed)
	return out
}

// errStart is the cause a turn ends with when its workspace or sandbox
// did not start; the turnSandbox holds why.
var errStart = errors.New("the workspace or the sandbox did not start")

// turnSandbox is a turn's workspace and sandbox, which start in the
// background.
type turnSandbox struct {
	done     chan struct{} // closed once both have started, or one failed
	restored bool          // the workspace was restored, so it is saved at the end
	how      string        // how: one of the api.Workspace* restore values
	dir      string        // the workspace's directory, once restored
	sb       *sandbox.Sandbox
	err      error
}

// startSandbox restores the conversation's workspace and starts the
// sandbox on it, in the background: F-TURN-01's step 7 (R-TURN-02). If
// either fails, it ends the turn through fail.
func (s *Server) startSandbox(ctx context.Context, log *slog.Logger, conversation string, from *workspace.Version, prepare func(dir string) error, cfg sandbox.Config, fail context.CancelCauseFunc) *turnSandbox {
	env := &turnSandbox{done: make(chan struct{})}
	go func() {
		defer close(env.done)
		start := time.Now()
		dir, how, err := s.cfg.Store.Open(ctx, conversation, from)
		restored := time.Since(start)
		if err != nil {
			env.err = fmt.Errorf("workspace: %w", err) // E10
			fail(errStart)
			return
		}
		env.restored, env.how, env.dir = true, how, dir
		if how == api.WorkspaceNew || how == api.WorkspaceMissing { // A3
			_, span := telemetry.Start(ctx, "write transcripts")
			perr := prepare(dir)
			telemetry.End(span, perr) // on failure the markers' pointers lead nowhere, and the turn goes on
		}
		cfg.Workspace = dir
		_, span := telemetry.Start(ctx, "start sandbox")
		env.sb, err = sandbox.Start(cfg)
		telemetry.End(span, err)
		if err != nil {
			env.err = err // E10
			fail(errStart)
			return
		}
		log.InfoContext(ctx, "sandbox", "workspace_took", restored.Round(time.Millisecond).String(), "took", time.Since(start).Round(time.Millisecond).String())
	}()
	return env
}

// started returns the sandbox if it has started, without waiting.
func (e *turnSandbox) started() *sandbox.Sandbox {
	select {
	case <-e.done:
		return e.sb
	default:
		return nil
	}
}

// get waits for the sandbox.
func (e *turnSandbox) get(ctx context.Context) (*sandbox.Sandbox, error) {
	select {
	case <-e.done:
		return e.sb, e.err
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// systemPrompt is a turn's whole system prompt: F-CTX-01.
func (s *Server) systemPrompt(instructions string, sources []*opened, skillList []api.Skill, plugins []api.Plugin, vision, saved bool, eg *api.Egress, subagents bool) string {
	// 2.
	system := s.system // A1
	switch {
	case eg != nil || !saved || subagents:
		system = harnessSection(&s.cfg, vision, saved, eg, subagents)
	case vision:
		system = s.systemVision // A1
	default:
	}
	// 1.
	return strings.TrimSpace(instructions) + "\n\n" + system +
		// 3.
		section(toolsSection(sources)) + section(skillsSection(skillList, hasPluginSkill(skillList, plugins))) + section(contextSection(plugins)) +
		// 4.
		section(memorySection(sources))
}

// offers reports whether a turn offers the sandbox's tool name: one of
// Config.Tools, and view only to a model that sees images.
func (s *Server) offers(name string, vision bool) bool {
	return slices.Contains(s.cfg.Tools, name) && (name != toolView || vision)
}

// section formats text as a system prompt section that follows another
// one. Empty text gives "".
func section(text string) string {
	if text == "" {
		return ""
	}
	return "\n\n" + text
}

// tunnel passes each connection on a unix socket on to upstream, and
// returns what closes it: F-RUN-04's steps 2 to 5.
func tunnel(path, upstream string, log *slog.Logger) (func(), error) {
	// 2.
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	if err != nil {
		return nil, err // E2
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	conns := map[net.Conn]bool{}
	track := func(c net.Conn, on bool) {
		mu.Lock()
		defer mu.Unlock()
		if on {
			conns[c] = true
		} else {
			delete(conns, c)
		}
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer func() { _ = c.Close() }()
				// 3.
				d := net.Dialer{Timeout: packageDialTimeout}
				u, err := d.DialContext(context.Background(), "tcp", upstream)
				if err != nil {
					log.Warn("egress", "error", err) // E1
					return
				}
				defer func() { _ = u.Close() }()
				track(c, true)
				track(u, true)
				defer track(c, false)
				defer track(u, false)
				pipe(c, u) // 4.
			})
		}
	}()
	// 5.
	return func() {
		_ = ln.Close()
		mu.Lock()
		for c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
		wg.Wait()
	}, nil
}

// pipe copies a and b both ways until each side ends, and passes a side's
// end on to the other as a half close.
func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		buf := make([]byte, 32<<10)
		for {
			n, err := src.Read(buf)
			if n > 0 {
				if _, werr := dst.Write(buf[:n]); werr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
}

// checkWorkspace says what is wrong with a turn's workspace versions, or
// "" if nothing is: each must have a name and a URL at origins.
func checkWorkspace(origins []string, ws *api.Workspace) string {
	if ws == nil {
		return ""
	}
	for _, v := range []struct {
		field string
		v     *api.WorkspaceVersion
	}{{"from", ws.From}, {"to", ws.To}} {
		if v.v == nil {
			continue
		}
		if !workspace.ValidVersion.MatchString(v.v.Version) {
			return fmt.Sprintf("workspace.%s.version must be 1 to 128 letters, digits, '.', '_' or '-'", v.field)
		}
		if problem := fetch.Check(origins, v.v.URL, "workspaces", "WORKSPACE_ORIGINS"); problem != "" {
			return fmt.Sprintf("workspace.%s.url: %s", v.field, problem)
		}
	}
	return ""
}

// version is a turn's workspace version as the store takes it, or nil.
func version(v *api.WorkspaceVersion) *workspace.Version {
	if v == nil {
		return nil
	}
	return &workspace.Version{Name: v.Version, URL: v.URL}
}
