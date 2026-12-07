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

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/egress"
	"github.com/den-agent/harness/sandbox"
	"github.com/den-agent/harness/telemetry"
)

// egressPort is the port the sandbox reaches the egress proxy on, and
// egressSocket the socket it is forwarded to.
const (
	egressPort   = 4874
	egressSocket = "egress.sock"
	egressURL    = "http://127.0.0.1:4874"
)

// egressEnv points the sandbox's programs at the egress proxy, and keeps
// the package proxy and agent-tool's socket direct.
var egressEnv = map[string]string{
	"HTTPS_PROXY": egressURL,
	"HTTP_PROXY":  egressURL,
	"https_proxy": egressURL,
	"http_proxy":  egressURL,
	"NO_PROXY":    "127.0.0.1,localhost",
	"no_proxy":    "127.0.0.1,localhost",
	// Node's fetch and http use the variables only when told to.
	"NODE_USE_ENV_PROXY": "1",
}

// checkEgress says what is wrong with a turn's egress, or "".
func (s *Server) checkEgress(e *api.Egress, sources []api.Source) string {
	if e == nil {
		return ""
	}
	if !s.cfg.Egress {
		return "egress: this runtime has no egress"
	}
	if len(e.Hosts) == 0 && !e.Ask {
		return "egress: want hosts, ask, or both"
	}
	for _, h := range e.Hosts {
		if err := egress.CheckPattern(h); err != nil {
			return "egress: " + err.Error()
		}
	}
	if e.Ask && slices.ContainsFunc(sources, func(src api.Source) bool { return src.Name == api.EgressSource }) {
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
	secrets  []string        // the names of the turn's secrets, which an ask names
	b        *broker         // nil: there is no caller to ask
	commands func() []string // the bash commands running now
	log      *slog.Logger

	mu      sync.Mutex
	decided map[string]egress.Decision // by host:port, once asked or refused
	asking  map[string]chan struct{}   // closed when the ask's answer is in decided
	notes   []string                   // lines for the model, not yet given
	uses    map[string]*api.EgressUse
}

// newEgressTurn returns a turn's egress. On a turn with secrets, a host
// pattern of every host ("*", "*:port") counts for none: a host the turn
// does not name is asked of the caller, or refused, so no command reaches
// an unknown host with a secret and no one asked.
func newEgressTurn(e *api.Egress, secrets []string, b *broker, commands func() []string, log *slog.Logger) *egressTurn {
	hosts := e.Hosts
	if len(secrets) > 0 {
		hosts = slices.DeleteFunc(slices.Clone(hosts), egress.Every)
	}
	return &egressTurn{
		hosts: hosts, ask: e.Ask, secrets: secrets, b: b, commands: commands, log: log,
		decided: map[string]egress.Decision{}, asking: map[string]chan struct{}{}, uses: map[string]*api.EgressUse{},
	}
}

// serve starts the turn's proxy on a socket in dir, which the sandbox
// reaches at egressPort.
func (e *egressTurn) serve(ctx context.Context, dir string, dial func(context.Context, string, int) (net.Conn, error)) (func(), error) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "unix", filepath.Join(dir, egressSocket))
	if err != nil {
		return nil, err
	}
	p := &egress.Proxy{Decide: e.decide, Dial: dial, Done: e.done, Log: e.log}
	return p.Serve(ctx, ln), nil
}

// sandboxConfig adds the proxy's forward and variables to a turn's
// sandbox.
func sandboxConfig(cfg sandbox.Config) sandbox.Config {
	env := make(map[string]string, len(cfg.Env)+len(egressEnv))
	maps.Copy(env, cfg.Env)
	maps.Copy(env, egressEnv)
	cfg.Env = env
	cfg.Forwards = append(slices.Clip(cfg.Forwards), sandbox.Forward{Port: egressPort, Socket: egressSocket})
	return cfg
}

// decide is the proxy's: a listed host goes through; any other is asked
// of the caller once a turn, and the answer kept, or refused.
func (e *egressTurn) decide(ctx context.Context, host string, port int) egress.Decision {
	for _, p := range e.hosts {
		if egress.Match(p, host, port) {
			return egress.Decision{Verdict: egress.Listed}
		}
	}
	key := net.JoinHostPort(host, strconv.Itoa(port))
	e.mu.Lock()
	for {
		if d, ok := e.decided[key]; ok {
			e.mu.Unlock()
			return d
		}
		ch, ok := e.asking[key]
		if !ok {
			break
		}
		e.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return egress.Decision{Verdict: egress.Refused, Reason: msgEgressTurnEnded}
		}
		e.mu.Lock()
	}
	if !e.ask || e.b == nil {
		d := egress.Decision{Verdict: egress.Refused, Reason: msgEgressNotListed}
		e.decided[key] = d
		e.mu.Unlock()
		return d
	}
	ch := make(chan struct{})
	e.asking[key] = ch
	e.mu.Unlock()
	d, final := e.askCaller(ctx, host, port)
	e.mu.Lock()
	delete(e.asking, key)
	if final {
		e.decided[key] = d
	}
	e.mu.Unlock()
	close(ch)
	return d
}

// askCaller asks the caller whether the turn may reach host: a call of
// api.EgressSource and api.EgressAskTool, in a span of its own. final is
// false when no answer came, so the next connection asks again.
func (e *egressTurn) askCaller(ctx context.Context, host string, port int) (d egress.Decision, final bool) {
	ctx, span := telemetry.Start(ctx, "call "+api.EgressSource+" "+api.EgressAskTool, telemetry.Source.String(api.EgressSource),
		telemetry.EgressHost.String(host), telemetry.EgressPort.Int(port))
	defer span.End()
	input, _ := json.Marshal(api.EgressAsk{Host: host, Port: port, Commands: e.commands(), Secrets: e.secrets})
	id, wait := e.b.send(ctx, api.EgressSource, api.EgressAskTool, input, nil)
	res, err := e.b.wait(ctx, id, wait, e.b.turn.pausing)
	switch {
	case errors.Is(err, errPaused):
		span.SetAttributes(telemetry.Paused.Bool(true))
		return egress.Decision{Verdict: egress.Refused, Reason: msgEgressTurnPaused}, false
	case err != nil:
		telemetry.Fail(span, err)
		return egress.Decision{Verdict: egress.Refused, Reason: msgEgressTurnEnded}, false
	case res.Awaiting: // the person has not decided: no connection until they do
		span.SetAttributes(telemetry.Awaiting.Bool(true))
		return egress.Decision{Verdict: egress.Refused, Reason: msgEgressUndecided}, false
	case res.Declined != nil:
		span.SetAttributes(telemetry.Declined.Bool(true))
		return egress.Decision{Verdict: egress.Declined, Reason: cmp.Or(strings.TrimSpace(res.Declined.Reason), "no reason given")}, true
	case res.Error != "":
		telemetry.Fail(span, errToolFailed)
		return egress.Decision{Verdict: egress.Refused, Reason: msgEgressNotAsked(res.Error)}, false
	}
	return egress.Decision{Verdict: egress.Asked}, true
}

// done is the proxy's: it counts the connection, and keeps a line for the
// model if it was not let through.
func (e *egressTurn) done(c egress.Conn) {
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
	if !c.Verdict.Allowed() {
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

// used is what the turn reached, for its result.
func (e *egressTurn) used() []api.EgressUse {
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

// withEgressLines adds the lines of connections not let through to the
// result of the bash call that ran while they were made, before its last
// line, which stays the exit code.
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
			if lines := e.take(); len(lines) > 0 && err == nil {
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
// lines no bash result took, such as a job's: unless the model has
// answered and nothing else comes, when the job's own end says it.
func withEgressNotices(next func(context.Context, bool) ([]agent.Message, bool), e *egressTurn) func(context.Context, bool) ([]agent.Message, bool) {
	if e == nil {
		return next
	}
	return func(ctx context.Context, answered bool) ([]agent.Message, bool) {
		add, pause := next(ctx, answered)
		if len(add) > 0 || !answered {
			if lines := e.take(); len(lines) > 0 {
				add = append(add, agent.Message{Role: agent.RoleUser, Content: strings.Join(lines, "\n"), Notice: true})
			}
		}
		return add, pause
	}
}
