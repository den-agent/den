// Package server is den's turn service. The caller sends
// POST /v1/turns once per turn. For each turn the runtime restores the
// conversation's workspace, starts a sandbox, runs the agent loop and
// streams events back over SSE. It then kills the sandbox and saves the
// workspace. Nothing is kept in memory between turns.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/sandbox"
	"github.com/den-agent/harness/skills"
	"github.com/den-agent/harness/workspace"
)

// Workspaces keeps each conversation's workspace between turns.
// *workspace.Store is the production implementation.
type Workspaces interface {
	// Open returns the local directory of the conversation's workspace.
	Open(ctx context.Context, conversation string) (string, error)
	// Save stores the workspace until the next turn. By the time Save is
	// called, nothing is running in it anymore.
	Save(ctx context.Context, conversation string) error
}

var _ Workspaces = (*workspace.Store)(nil)

// Config configures a Server.
type Config struct {
	// Model is used for turns that do not name a model. NewModel, if set,
	// builds the model for a turn that names its own model or gateway key.
	// That lets the caller send a separate gateway key per user, so that
	// key's budget applies.
	Model          agent.Model
	NewModel       func(model, key string) agent.Model
	Store          Workspaces
	WorkspaceLimit int64          // the store's MaxSize, stated in the harness section; 0 means 1GB
	Sandbox        sandbox.Config // template for every turn's sandbox: Env, ReadOnly, Cgroup, Limits, MaxInline

	// Key is the secret the caller sends as "Authorization: Bearer <Key>".
	Key string
	// Sources are the tool sources every turn gets. Each one is a command
	// in the sandbox (see Source).
	Sources []Source
	// ToolCommand is the path of agent-tool in the sandbox. "" means
	// DefaultToolCommand.
	ToolCommand string
	// PackageProxy is the host:port of a git-pkgs/proxy, which serves npm,
	// PyPI and Go modules from one address and holds back versions newer
	// than its cooldown. The sandbox reaches it at 127.0.0.1:4873, which
	// must be its base_url, since the proxy writes that address into the
	// download URLs it returns. "" means no package installs.
	PackageProxy string
	// Skills fetches and caches the skills a turn names, from the URLs the
	// turn gives. If it is nil, turns cannot use skills. MaxCatalogBytes
	// is how many bytes the skills' catalog may take in the system prompt,
	// one line per skill; 0 means 8KB. A turn whose skills take more gets
	// a 400.
	Skills          *skills.Store
	MaxCatalogBytes int
	// Tools are the sandbox's tools a turn offers, by name: bash, and
	// optionally write and edit. nil means all three. Every model gets the
	// same ones: with bash alone, models write wrong files and report them
	// as done (experiments 0003 to 0005).
	Tools []string

	MaxTurns    int           // turns running at once; 0 means 16. One more gets a 503.
	MaxDeadline time.Duration // the longest a turn may run; 0 means 30 minutes
	ExpireDays  int           // days the bucket's lifecycle rule keeps an unused workspace, stated in the harness section; 0 means 7
	Log         *slog.Logger
}

// packageProxyPort is the port the sandbox reaches the package proxy on,
// and packageEnv points pip, npm and go at it.
const packageProxyPort = 4873

var packageEnv = map[string]string{
	"npm_config_registry": "http://127.0.0.1:4873/npm/",
	"PIP_INDEX_URL":       "http://127.0.0.1:4873/pypi/simple/",
	"PIP_TRUSTED_HOST":    "127.0.0.1",
	"GOPROXY":             "http://127.0.0.1:4873/go",
}

const packageSocket = "packages.sock"

// Server is the runtime's HTTP handler.
type Server struct {
	cfg    Config
	system string // the harness section
	mux    *http.ServeMux
	slots  chan struct{}

	mu       sync.Mutex
	busy     map[string]*running // conversations with a turn running
	draining bool                // Drain was called: no new turns
	turns    sync.WaitGroup      // the turns in busy
}

// running is a turn in progress. It holds the state that the turn's
// controls (pause, stop, steer) change.
type running struct {
	turnID string
	stop   context.CancelCauseFunc

	mu     sync.Mutex
	steers []agent.Message
	pause  bool
	closed bool // the turn is ending and accepts no more controls
}

// between is called before each model call. It returns the steers that
// arrived since the last call and whether to pause. Once the model has
// answered and no steer is waiting, the turn closes, so a late steer is
// refused instead of silently lost.
func (t *running) between(answered bool) ([]agent.Message, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	add := t.steers
	t.steers = nil
	if answered && len(add) == 0 {
		t.closed = true
	}
	return add, t.pause
}

func (t *running) close() {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
}

// New checks cfg, fills in defaults and returns a Server.
func New(cfg Config) (*Server, error) {
	if (cfg.Model == nil && cfg.NewModel == nil) || cfg.Store == nil {
		return nil, errors.New("server: Model or NewModel, and Store, are required")
	}
	if cfg.MaxTurns <= 0 {
		cfg.MaxTurns = 16
	}
	if cfg.MaxDeadline <= 0 {
		cfg.MaxDeadline = 30 * time.Minute
	}
	if cfg.ExpireDays <= 0 {
		cfg.ExpireDays = 7
	}
	if cfg.WorkspaceLimit <= 0 {
		cfg.WorkspaceLimit = 1 << 30
	}
	if cfg.Sandbox.MaxInline <= 0 {
		cfg.Sandbox.MaxInline = 4 << 10
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Tools == nil {
		cfg.Tools = []string{"bash", "write", "edit"}
	}
	if !slices.Contains(cfg.Tools, "bash") || slices.ContainsFunc(cfg.Tools, func(n string) bool { return n != "bash" && n != "write" && n != "edit" }) {
		return nil, fmt.Errorf("server: tools %v: want bash, and optionally write and edit", cfg.Tools)
	}
	if cfg.MaxCatalogBytes <= 0 {
		cfg.MaxCatalogBytes = 8 << 10
	}
	if cfg.ToolCommand == "" {
		cfg.ToolCommand = DefaultToolCommand
	}
	if err := checkSources(cfg.Sources); err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, slots: make(chan struct{}, cfg.MaxTurns), busy: map[string]*running{}}
	env := map[string]string{}
	maps.Copy(env, cfg.Sandbox.Env)
	var forwards []sandbox.Forward
	if cfg.PackageProxy != "" {
		forwards = append(forwards, sandbox.Forward{Port: packageProxyPort, Socket: packageSocket})
		maps.Copy(env, packageEnv)
	}
	commands := map[string]string{}
	maps.Copy(commands, cfg.Sandbox.Commands)
	if len(cfg.Sources) > 0 {
		env[toolSocketEnv] = sandbox.SocketDir + "/" + toolSocket
		for _, src := range cfg.Sources {
			commands[src.Name] = cfg.ToolCommand
		}
	}
	s.cfg.Sandbox.Env, s.cfg.Sandbox.Forwards, s.cfg.Sandbox.Commands = env, forwards, commands
	s.mux = s.routes()
	s.system = harness(&s.cfg)
	return s, nil
}

// TurnRequest is the body of POST /v1/turns.
type TurnRequest struct {
	ConversationID string          `json:"conversation_id"`
	TurnID         string          `json:"turn_id,omitempty"` // the caller's ID for the turn, which controls must name
	Instructions   string          `json:"instructions"`      // the caller's part of the system prompt
	History        []agent.Message `json:"history"`
	Token          string          `json:"token,omitempty"`     // the turn's token, which a source may add to its calls (see Source.Token)
	Skills         []skills.Ref    `json:"skills,omitempty"`    // the turn's skills, mounted at /skills and listed in the system prompt
	Model          string          `json:"model,omitempty"`     // the model name at the gateway; "" means the runtime's default
	ModelKey       string          `json:"model_key,omitempty"` // the gateway key for this turn; "" means the runtime's own
	Deadline       time.Time       `json:"deadline,omitzero"`   // capped at MaxDeadline from now
}

// TurnResult is the data of a turn's last SSE event, "result".
type TurnResult struct {
	Messages []agent.Message `json:"messages"` // what the turn added; the same messages as in the step events
	Usage    agent.Usage     `json:"usage"`
	Stop     string          `json:"stop,omitempty"`
	// Error is set when the turn failed, because a model call failed or
	// the workspace or sandbox did not start. Messages still holds the
	// steps that finished.
	Error string `json:"error,omitempty"`
	// WorkspaceError is set when the workspace could not be saved. The
	// previously saved workspace is kept.
	WorkspaceError string `json:"workspace_error,omitempty"`
	// SkillErrors says, by skill name, why a skill the turn named was left
	// out: its fetch failed or its bundle is bad. The turn ran without it.
	SkillErrors map[string]string `json:"skill_errors,omitempty"`
}

// ControlRequest is the body of POST /v1/turns/{conversation_id}/pause,
// /stop and /steer. TurnID must name the turn that is running, so a
// control meant for a turn that has already ended never affects the next
// one.
type ControlRequest struct {
	TurnID  string `json:"turn_id"`
	Content string `json:"content,omitempty"` // steer: what the user wrote
	Context string `json:"context,omitempty"` // steer: used as the user message's Context
}

// ServeHTTP serves POST /v1/turns, the turn controls and /healthz.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("POST /v1/turns", s.authorized(s.turn))
	mux.HandleFunc("POST /v1/turns/{conversation}/{action}", s.authorized(func(w http.ResponseWriter, r *http.Request) {
		s.control(w, r, r.PathValue("conversation"), r.PathValue("action"))
	}))
	return mux
}

func (s *Server) authorized(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.Key != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.cfg.Key)) != 1 {
			httpError(w, http.StatusUnauthorized, "bad key")
			return
		}
		h(w, r)
	}
}

// ConversationID is the form a conversation's ID must have: it names the
// workspace's directory and object.
var ConversationID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// The turn controls, the last part of their path.
const (
	actionPause = "pause"
	actionStop  = "stop"
	actionSteer = "steer"
)

// control pauses, stops or steers the turn running in a conversation.
// A pause takes effect once the running tool calls finish. A stop takes
// effect at once and kills running commands. A steer is added to the
// history before the next model call. A 404 means no such turn is running.
func (s *Server) control(w http.ResponseWriter, r *http.Request, conversation, action string) {
	var req ControlRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "body: "+err.Error())
		return
	}
	if action == actionSteer && strings.TrimSpace(req.Content) == "" {
		httpError(w, http.StatusBadRequest, "content is empty")
		return
	}
	if action != actionPause && action != actionStop && action != actionSteer {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	t := s.busy[conversation]
	s.mu.Unlock()
	if t == nil || t.turnID != req.TurnID {
		httpError(w, http.StatusNotFound, "no such turn is running")
		return
	}
	t.mu.Lock()
	closed := t.closed
	switch {
	case closed:
	case action == actionPause:
		t.pause = true
	case action == actionSteer:
		t.steers = append(t.steers, agent.Message{Role: agent.RoleUser, Content: req.Content, Context: req.Context})
	default: // a stop is sent once t.mu is free
	}
	t.mu.Unlock()
	if closed {
		httpError(w, http.StatusNotFound, "the turn is ending")
		return
	}
	if action == actionStop {
		t.stop(agent.ErrStopped)
	}
	w.WriteHeader(http.StatusNoContent)
}

func httpError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// keepalive is how often a turn's stream gets a comment line.
var keepalive = 15 * time.Second

func (s *Server) turn(w http.ResponseWriter, r *http.Request) {
	var req TurnRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "body: "+err.Error())
		return
	}
	skillProblem := s.checkSkills(req.Skills)
	switch {
	case !ConversationID.MatchString(req.ConversationID):
		httpError(w, http.StatusBadRequest, "conversation_id must be 1 to 128 letters, digits, _ or -")
		return
	case strings.TrimSpace(req.Instructions) == "":
		httpError(w, http.StatusBadRequest, "instructions are empty")
		return
	case len(req.History) == 0:
		httpError(w, http.StatusBadRequest, "history is empty")
		return
	case req.Token == "" && s.needsToken():
		httpError(w, http.StatusBadRequest, "token is empty")
		return
	case skillProblem != "":
		httpError(w, http.StatusBadRequest, skillProblem)
		return
	case s.cfg.Model == nil && req.Model == "":
		httpError(w, http.StatusBadRequest, "model is empty, and the runtime has no default")
		return
	case s.cfg.NewModel == nil && (req.Model != "" || req.ModelKey != ""):
		httpError(w, http.StatusBadRequest, "this runtime takes no model or model_key from the turn")
		return
	}
	if last := req.History[len(req.History)-1].Role; last != agent.RoleUser && last != agent.RoleTool {
		httpError(w, http.StatusBadRequest, fmt.Sprintf("history ends with a %s message; want user or tool", last))
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		httpError(w, http.StatusServiceUnavailable, "too many turns running")
		return
	}
	deadline := time.Now().Add(s.cfg.MaxDeadline)
	if !req.Deadline.IsZero() && req.Deadline.Before(deadline) {
		deadline = req.Deadline
	}
	dctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	ctx, stop := context.WithCancelCause(dctx)
	defer stop(nil)
	t := &running{turnID: req.TurnID, stop: stop}
	if status, msg := s.lock(req.ConversationID, t); status != 0 {
		httpError(w, status, msg)
		return
	}
	defer s.unlock(req.ConversationID)
	log := s.cfg.Log.With("conversation", req.ConversationID)
	// The skills are opened before the stream starts, so a turn whose
	// catalog does not fit gets a 400.
	skillList, skillErrors, err := s.openSkills(ctx, log, req.Skills)
	if err != nil {
		httpError(w, http.StatusGatewayTimeout, "skills: "+err.Error())
		return
	}
	if problem := overBudget(skillList, s.cfg.MaxCatalogBytes); problem != "" {
		httpError(w, http.StatusBadRequest, problem)
		return
	}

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
	// A comment line every keepalive keeps proxies and load balancers
	// from closing a stream that is quiet while a command or a model call
	// runs. SSE clients skip comments.
	quiet := make(chan struct{})
	go func() {
		tick := time.NewTicker(keepalive)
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
	res := s.run(ctx, log, req, skillList, t.between, func(e agent.Event) { send(e.Type, e) })
	res.SkillErrors = skillErrors
	t.close()
	if res.Messages == nil {
		res.Messages = []agent.Message{}
	}
	log.InfoContext(r.Context(), "turn", "stop", res.Stop, "error", res.Error, "workspace_error", res.WorkspaceError,
		"messages", len(res.Messages), "input_tokens", res.Usage.InputTokens, "cached_tokens", res.Usage.CachedTokens,
		"output_tokens", res.Usage.OutputTokens, "took", time.Since(start).Round(time.Millisecond).String())
	send("result", res)
}

// lock makes t the running turn of a conversation, or returns the status
// and error of why it can't be.
func (s *Server) lock(id string, t *running) (status int, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.draining:
		return http.StatusServiceUnavailable, "the runtime is shutting down"
	case s.busy[id] != nil:
		return http.StatusConflict, "a turn is already running in this conversation"
	default:
	}
	s.busy[id] = t
	s.turns.Add(1)
	return 0, ""
}

func (s *Server) unlock(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, id)
	s.turns.Done()
}

// Drain refuses new turns with a 503 and waits for the running ones to
// end. If ctx ends first, it pauses them: each one stops once its running
// tool calls finish, saves its workspace and sends its result with stop
// "paused", which the caller can resume on another runtime. Drain returns
// when every turn has ended, so its handler has sent the result; then
// [http.Server.Shutdown] can close the connections.
func (s *Server) Drain(ctx context.Context) {
	s.mu.Lock()
	s.draining = true
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.turns.Wait(); close(done) }()
	select {
	case <-done:
		return
	case <-ctx.Done():
	}
	s.mu.Lock()
	for _, t := range s.busy {
		t.mu.Lock()
		t.pause = true
		t.mu.Unlock()
	}
	s.mu.Unlock()
	<-done
}

func (s *Server) run(ctx context.Context, log *slog.Logger, req TurnRequest, skillList []skills.Skill, between func(bool) ([]agent.Message, bool), emit func(agent.Event)) (res TurnResult) {
	dir, err := s.cfg.Store.Open(ctx, req.ConversationID)
	if err != nil {
		return TurnResult{Error: "workspace: " + err.Error()}
	}
	// Saving uses its own context, so a turn that ran out of time still
	// keeps its work.
	defer func() {
		saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if serr := s.cfg.Store.Save(saveCtx, req.ConversationID); serr != nil {
			res.WorkspaceError = serr.Error()
		}
	}()

	sockets, err := os.MkdirTemp("", "agent-turn-")
	if err != nil {
		return TurnResult{Error: err.Error()}
	}
	defer func() { _ = os.RemoveAll(sockets) }()
	var closers []func()
	defer func() {
		for _, c := range closers {
			c()
		}
	}()
	sources := s.openSources(ctx, log, req)
	if len(sources) > 0 {
		c, berr := toolBroker(filepath.Join(sockets, toolSocket), sources, log)
		if berr != nil {
			return TurnResult{Error: "tool broker: " + berr.Error()}
		}
		closers = append(closers, c)
	}
	if s.cfg.PackageProxy != "" {
		c, eerr := egress(filepath.Join(sockets, packageSocket), s.cfg.PackageProxy, log.With("egress", "packages"))
		if eerr != nil {
			return TurnResult{Error: "package proxy: " + eerr.Error()}
		}
		closers = append(closers, c)
	}

	cfg := s.cfg.Sandbox
	cfg.Workspace, cfg.Sockets = dir, sockets
	cfg.Mounts = append(slices.Clip(cfg.Mounts), skillMounts(skillList)...)
	sb, err := sandbox.Start(cfg)
	if err != nil {
		return TurnResult{Error: err.Error()}
	}
	defer func() { _ = sb.Close() }() // runs before the deferred save above

	model := s.cfg.Model
	if req.Model != "" || req.ModelKey != "" {
		model = s.cfg.NewModel(req.Model, req.ModelKey)
	}
	a, err := agent.New(agent.Config{
		Model:        model,
		Instructions: s.systemPrompt(req.Instructions, sources, skillList),
		Tools:        slices.DeleteFunc(sb.Tools(), func(t agent.Tool) bool { return !slices.Contains(s.cfg.Tools, t.Name) }),
	})
	if err != nil {
		return TurnResult{Error: err.Error()}
	}
	out, err := a.Run(ctx, agent.Turn{History: req.History, Between: between}, emit)
	res = TurnResult{Messages: out.Messages, Usage: out.Usage, Stop: out.Stop}
	if err != nil {
		res.Error = err.Error()
	}
	return res
}

// needsToken reports whether any source needs the turn's token.
func (s *Server) needsToken() bool {
	for _, src := range s.cfg.Sources {
		if src.Token {
			return true
		}
	}
	return false
}

// systemPrompt is a turn's whole system prompt: the caller's instructions,
// then the harness, tools and skills sections.
func (s *Server) systemPrompt(instructions string, sources []*opened, skillList []skills.Skill) string {
	return strings.TrimSpace(instructions) + "\n\n" + s.system + section(toolsSection(sources)) + section(skillsSection(skillList))
}

// section formats text as a system prompt section that follows another
// one. Empty text gives "".
func section(text string) string {
	if text == "" {
		return ""
	}
	return "\n\n" + text
}

// egress passes each connection on a unix socket on to upstream. This is
// how the sandbox reaches one registry mirror.
func egress(path, upstream string, log *slog.Logger) (func(), error) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	if err != nil {
		return nil, err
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
				d := net.Dialer{Timeout: 10 * time.Second}
				u, err := d.DialContext(context.Background(), "tcp", upstream)
				if err != nil {
					log.Warn("egress", "error", err)
					return
				}
				defer func() { _ = u.Close() }()
				track(c, true)
				track(u, true)
				defer track(c, false)
				defer track(u, false)
				pipe(c, u)
			})
		}
	}()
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
