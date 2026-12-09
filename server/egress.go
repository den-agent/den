package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/egress"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/telemetry"
)

// egressPort is the port the sandbox reaches the egress proxy on, and
// egressSocket the socket it is forwarded to (F-EGR-01).
const (
	egressPort   = 4874
	egressSocket = "egress.sock"
	egressURL    = "http://127.0.0.1:4874"
)

// egressEnv points the sandbox's programs at the egress proxy, and keeps
// the package proxy and agent-tool's socket direct.
var egressEnv = map[string]string{
	"HTTPS_PROXY":        egressURL,
	"HTTP_PROXY":         egressURL,
	"https_proxy":        egressURL,
	"http_proxy":         egressURL,
	"NO_PROXY":           "127.0.0.1,localhost",
	"no_proxy":           "127.0.0.1,localhost",
	"NODE_USE_ENV_PROXY": "1",
}

// checkEgress says what is wrong with a turn's egress, or "": F-EGR-01's
// step 1.
func (s *Server) checkEgress(e *api.Egress, sources []api.Source) string {
	// 1.
	if e == nil { // A1
		return ""
	}
	if !s.cfg.Egress { // E1
		return "egress: this runtime has no egress"
	}
	if len(e.Hosts) == 0 && !e.Ask { // E2
		return "egress: want hosts, ask, or both"
	}
	for _, h := range e.Hosts {
		if err := egress.CheckPattern(h); err != nil { // E3
			return "egress: " + err.Error()
		}
	}
	if e.Ask && slices.ContainsFunc(sources, func(src api.Source) bool { return src.Name == api.EgressSource }) { // E4
		return fmt.Sprintf("source %q: the name is the one den asks the caller about hosts by", api.EgressSource)
	}
	return ""
}

// egressTurn is a turn's egress: what its proxy decides, the lines the
// model is told of connections not let through, and what the turn
// reached.
type egressTurn struct {
	hosts    []string
	ask      bool
	every    bool            // hosts holds "*", which counts only while the turn has no secret
	secrets  func() []string // the names of the turn's secrets, which an ask names
	b        *broker         // nil: there is no caller to ask
	commands func() []string // the bash commands running now
	log      *slog.Logger

	mu      sync.Mutex
	decided map[string]decision      // by host:port, once asked or refused
	asking  map[string]chan struct{} // closed when the ask's answer is in decided
	notes   []string                 // lines for the model, not yet given
	uses    map[string]*api.EgressUse
}

// newEgressTurn returns a turn's egress, with F-SEC-01's A2 on a turn
// with secrets.
//
// secrets gives the names of the turn's secrets as they stand, which a
// caller's guardrails may add to mid-turn.
func newEgressTurn(e *api.Egress, secrets func() []string, b *broker, commands func() []string, log *slog.Logger) *egressTurn {
	return &egressTurn{
		hosts: e.Hosts, every: slices.ContainsFunc(e.Hosts, egress.Every), ask: e.Ask, secrets: secrets, b: b, commands: commands, log: log,
		decided: map[string]decision{}, asking: map[string]chan struct{}{}, uses: map[string]*api.EgressUse{},
	}
}

// decision is a host and port's answer for the turn, with the names of
// the secrets the turn held when the caller allowed it.
type decision struct {
	egress.Decision

	held []string
}

// stale says whether an allowed decision no longer holds: the turn holds
// a secret it did not hold then (R-EGR-04).
func (d decision) stale(now []string) bool {
	return d.Verdict == egress.Asked && slices.ContainsFunc(now, func(n string) bool { return !slices.Contains(d.held, n) })
}

// secretNames returns the names of the turn's secrets as they stand.
func (e *egressTurn) secretNames() []string {
	if e.secrets == nil {
		return nil
	}
	return e.secrets()
}

// serve starts the turn's proxy on a socket in dir, which the sandbox
// reaches at egressPort: F-EGR-01's step 2.
func (e *egressTurn) serve(ctx context.Context, dir string, dial func(context.Context, string, int) (net.Conn, error)) (func(), error) {
	// 2.
	ln, err := (&net.ListenConfig{}).Listen(ctx, "unix", filepath.Join(dir, egressSocket))
	if err != nil {
		return nil, err // E5
	}
	p := &egress.Proxy{Decide: e.decide, Dial: dial, Done: e.done, Log: e.log}
	return p.Serve(ctx, ln), nil
}

// sandboxConfig adds the proxy's forward and variables to a turn's
// sandbox: F-EGR-01's step 3.
func sandboxConfig(cfg sandbox.Config) sandbox.Config {
	// 3. R-EGR-01
	env := make(map[string]string, len(cfg.Env)+len(egressEnv))
	maps.Copy(env, cfg.Env)
	maps.Copy(env, egressEnv)
	cfg.Env = env
	cfg.Forwards = append(slices.Clip(cfg.Forwards), sandbox.Forward{Port: egressPort, Socket: egressSocket})
	return cfg
}

// decide is the proxy's Decide, F-EGR-02's step 4.
func (e *egressTurn) decide(ctx context.Context, host string, port int) egress.Decision {
	// 4.
	names := e.secretNames()
	secret := e.every && len(names) > 0
	for _, p := range e.hosts {
		if secret && egress.Every(p) { // F-SEC-01 A2 · R-SEC-02
			continue
		}
		if egress.Match(p, host, port) {
			return egress.Decision{Verdict: egress.Listed}
		}
	}
	key := net.JoinHostPort(host, strconv.Itoa(port))
	e.mu.Lock()
	for {
		if d, ok := e.decided[key]; ok { // A2 · R-EGR-04
			if !d.stale(names) {
				e.mu.Unlock()
				return d.Decision
			}
			delete(e.decided, key) // A5
		}
		ch, ok := e.asking[key]
		if !ok {
			break
		}
		// A3
		e.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done(): // E8
			return egress.Decision{Verdict: egress.Refused, Reason: msgEgressTurnEnded}
		}
		e.mu.Lock()
	}
	if !e.ask || e.b == nil { // E4
		d := egress.Decision{Verdict: egress.Refused, Reason: msgEgressNotListed}
		e.decided[key] = decision{Decision: d}
		e.mu.Unlock()
		return d
	}
	// A1
	ch := make(chan struct{})
	e.asking[key] = ch
	e.mu.Unlock()
	held := e.secretNames()
	d, final := e.askCaller(ctx, host, port, held)
	e.mu.Lock()
	delete(e.asking, key)
	if final {
		e.decided[key] = decision{Decision: d, held: held}
	}
	e.mu.Unlock()
	close(ch)
	return d
}

// askCaller is F-EGR-02's A1: it asks the caller whether the turn may
// reach host with a call of api.EgressSource and api.EgressAskTool, in a
// span of its own. final is false when no answer came (R-EGR-04).
func (e *egressTurn) askCaller(ctx context.Context, host string, port int, secrets []string) (d egress.Decision, final bool) {
	ctx, span := telemetry.Start(ctx, "call "+api.EgressSource+" "+api.EgressAskTool, telemetry.Source.String(api.EgressSource),
		telemetry.EgressHost.String(host), telemetry.EgressPort.Int(port))
	defer span.End()
	input, _ := json.Marshal(api.EgressAsk{Host: host, Port: port, Commands: e.commands(), Secrets: secrets})
	id, wait := e.b.send(ctx, api.EgressSource, api.EgressAskTool, input, nil, "")
	res, err := e.b.wait(ctx, id, wait, e.b.turn.pausing)
	switch {
	case errors.Is(err, errPaused): // E8
		span.SetAttributes(telemetry.Paused.Bool(true))
		return egress.Decision{Verdict: egress.Refused, Reason: msgEgressTurnPaused}, false
	case err != nil: // E8
		telemetry.Fail(span, err)
		return egress.Decision{Verdict: egress.Refused, Reason: msgEgressTurnEnded}, false
	case res.Awaiting: // E6
		span.SetAttributes(telemetry.Awaiting.Bool(true))
		return egress.Decision{Verdict: egress.Refused, Reason: msgEgressUndecided}, false
	case res.Declined != nil: // E5
		span.SetAttributes(telemetry.Declined.Bool(true))
		return egress.Decision{Verdict: egress.Declined, Reason: cmp.Or(strings.TrimSpace(res.Declined.Reason), "no reason given")}, true
	case res.Error != "": // E7
		telemetry.Fail(span, errToolFailed)
		return egress.Decision{Verdict: egress.Refused, Reason: msgEgressNotAsked(res.Error)}, false
	}
	return egress.Decision{Verdict: egress.Asked}, true
}

// done is the proxy's Done: F-EGR-02's step 7, which counts the
// connection, and F-EGR-03's step 1.
func (e *egressTurn) done(c egress.Conn) {
	// F-EGR-02 7.
	key := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	e.mu.Lock()
	defer e.mu.Unlock()
	u := e.uses[key]
	if u == nil {
		u = &api.EgressUse{Host: c.Host, Port: c.Port}
		e.uses[key] = u
	}
	u.Verdict = string(c.Verdict)
	u.Connections++
	u.Sent += c.Sent
	u.Received += c.Received
	if !c.Verdict.Allowed() { // F-EGR-03 1.
		if n := msgEgress(c); !slices.Contains(e.notes, n) {
			e.notes = append(e.notes, n)
		}
	}
}

// The reasons a host is refused.
const (
	msgEgressNotListed  = "not one of the hosts this conversation may reach"
	msgEgressTurnEnded  = "the turn ended"
	msgEgressTurnPaused = "the turn paused before the user answered"
	msgEgressUndecided  = "the user has not decided yet"
)

func msgEgressNotAsked(err string) string { return "the user could not be asked: " + err }

// msgEgress is the line the model is told of a connection not let
// through.
func msgEgress(c egress.Conn) string {
	return fmt.Sprintf("[egress: %s was %s: %s]", hostPort(c.Host, c.Port), c.Verdict, c.Reason)
}

// hostPort names a host as the model wrote it: without the port when it
// is 443 or 80.
func hostPort(host string, port int) string {
	if port == 443 || port == 80 {
		return host
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// take returns the lines not given yet.
func (e *egressTurn) take() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := e.notes
	e.notes = nil
	return n
}

// used is what the turn reached, for its result: F-EGR-01's step 5.
func (e *egressTurn) used() []api.EgressUse {
	// 5.
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]api.EgressUse, 0, len(e.uses))
	for _, u := range e.uses {
		out = append(out, *u)
	}
	slices.SortFunc(out, func(a, b api.EgressUse) int {
		return cmp.Or(strings.Compare(a.Host, b.Host), a.Port-b.Port)
	})
	return out
}

// withEgressLines is F-EGR-03's step 2: it adds the lines of connections
// not let through to the result of the bash call that ran while they were
// made.
func withEgressLines(tools []agent.Tool, e *egressTurn) []agent.Tool {
	if e == nil {
		return tools
	}
	out := slices.Clone(tools)
	for i, t := range out {
		if t.Name != toolBash {
			continue
		}
		run := t.Run
		out[i].Run = func(ctx context.Context, input string) (string, error) {
			res, err := run(ctx, input)
			if err != nil {
				return res, err // A2: the lines wait for the notice
			}
			// 2. R-EGR-05
			if lines := e.take(); len(lines) > 0 {
				head, last := "", strings.TrimRight(res, "\n")
				if i := strings.LastIndexByte(last, '\n'); i >= 0 {
					head, last = last[:i+1], last[i+1:]
				}
				res = head + strings.Join(lines, "\n") + "\n" + last
			}
			return res, err
		}
	}
	return out
}

// withEgressNotices gives, as a notice before the next model call, the
// lines no bash result took: F-EGR-03's A1.
func withEgressNotices(next func(context.Context, bool) ([]agent.Message, bool), e *egressTurn) func(context.Context, bool) ([]agent.Message, bool) {
	if e == nil {
		return next
	}
	return func(ctx context.Context, answered bool) ([]agent.Message, bool) {
		add, pause := next(ctx, answered)
		// A1
		// E1: the model answered and nothing else came.
		if len(add) > 0 || !answered {
			if lines := e.take(); len(lines) > 0 {
				add = append(add, agent.Message{Role: agent.RoleUser, Content: strings.Join(lines, "\n"), Notice: true})
			}
		}
		return add, pause
	}
}
