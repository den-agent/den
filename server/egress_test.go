package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/egress"
	"github.com/den-agent/den/sandbox"
)

// egressHosts serves every host the proxy lets through: plain HTTP on
// port 80, TLS on 443.
func egressHosts(t *testing.T) func(ctx context.Context, host string, port int) (net.Conn, error) {
	t.Helper()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "hello from "+r.Host+r.URL.Path+"\n")
	})
	plain, tlsSrv := httptest.NewServer(h), httptest.NewTLSServer(h)
	t.Cleanup(plain.Close)
	t.Cleanup(tlsSrv.Close)
	return func(ctx context.Context, _ string, port int) (net.Conn, error) {
		addr := plain.Listener.Addr().String()
		if port == 443 {
			addr = tlsSrv.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
}

// A turn's commands reach a listed host at once, a host the caller allows
// once asked, and not a host it declines; the answer holds for the turn,
// and the model reads a line for the declined one.
// F-EGR-02 4, A1, A2, E5. F-EGR-03 1, 2. F-EGR-01 5.
func TestEgress(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{
		"$ curl -sS http://listed.example.com/a",
		"$ curl -sSk https://asked.example.com/b",
		"$ curl -sSk https://nope.example.com/c",
		"$ curl -sSk https://asked.example.com/d && curl -sSk https://nope.example.com/e",
		"done",
	}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Egress: true, EgressDial: egressHosts(t)})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	var mu sync.Mutex
	var asked []api.EgressAsk
	ask := client.Egress(func(_ context.Context, a api.EgressAsk) error {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, a)
		if a.Host == "nope.example.com" {
			return client.Declined("not for this task")
		}
		return nil
	})
	events, res := start(t, hs.URL, api.TurnRequest{
		ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")},
		Egress: &api.Egress{Hosts: []string{"listed.example.com"}, Ask: true},
	}, ask)
	if res.Error != "" {
		t.Fatal(res.Error)
	}
	var outs []string
	for _, e := range events {
		if e.Type == agent.EventToolResult {
			outs = append(outs, e.Output)
		}
	}
	if len(outs) != 4 {
		t.Fatalf("%d results: %q", len(outs), outs)
	}
	for i, want := range []string{
		"hello from listed.example.com/a",
		"hello from asked.example.com/b",
		"[egress: nope.example.com was declined: not for this task]",
		"hello from asked.example.com/d",
	} {
		if !strings.Contains(outs[i], want) {
			t.Errorf("result %d: %q, want %q", i+1, outs[i], want)
		}
	}
	if strings.Contains(outs[2], "hello") || !strings.Contains(outs[3], "[egress: nope.example.com was declined") {
		t.Errorf("results 3 and 4: %q %q", outs[2], outs[3])
	}
	if len(asked) != 2 || asked[0].Host != "asked.example.com" || asked[0].Port != 443 ||
		!slices.Contains(asked[0].Commands, "curl -sSk https://asked.example.com/b") {
		t.Errorf("asked %+v", asked)
	}
	byHost := map[string]api.EgressUse{}
	for _, u := range res.Egress {
		byHost[u.Host] = u
	}
	if u := byHost["asked.example.com"]; u.Verdict != "asked" || u.Connections != 2 || u.Received == 0 {
		t.Errorf("asked.example.com: %+v", u)
	}
	if u := byHost["nope.example.com"]; u.Verdict != "declined" || u.Connections != 2 || u.Sent != 0 {
		t.Errorf("nope.example.com: %+v", u)
	}
	if u := byHost["listed.example.com"]; u.Verdict != "listed" || u.Port != 80 {
		t.Errorf("listed.example.com: %+v", u)
	}
}

// Without ask, a host not listed is refused; a listed private address is
// refused whatever the turn allows; and a turn without egress has no
// proxy.
// F-EGR-02 E3, E4. F-EGR-01 A1.
func TestEgressRefused(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{
		"$ curl -sS https://other.example.com/",
		"$ curl -sS http://10.1.2.3/",
		"done",
	}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Egress: true})
	if err != nil {
		t.Fatal(err)
	}
	var outs []string
	res := srv.run(t.Context(), srv.cfg.Log, api.TurnRequest{
		ConversationID: "r", Instructions: "x", History: []agent.Message{agent.User("go")},
		Egress: &api.Egress{Hosts: []string{"10.1.2.3"}},
	}, nil, nil, nil, func(_ string, v any) {
		if e, ok := v.(agent.Event); ok && e.Type == agent.EventToolResult {
			outs = append(outs, e.Output)
		}
	})
	if res.Error != "" || len(outs) != 2 {
		t.Fatalf("%+v %q", res, outs)
	}
	if !strings.Contains(outs[0], "[egress: other.example.com was refused: not one of the hosts this conversation may reach]") {
		t.Errorf("result 1: %q", outs[0])
	}
	if !strings.Contains(outs[1], "[egress: 10.1.2.3 was refused: ") || !strings.Contains(outs[1], "private address") {
		t.Errorf("result 2: %q", outs[1])
	}

	m2 := &script{steps: []string{"$ env | grep -ci '_proxy='; true", "done"}}
	srv2, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m2, Store: &dirs{root: t.TempDir()}, Egress: true})
	if err != nil {
		t.Fatal(err)
	}
	outs = nil
	srv2.run(t.Context(), srv2.cfg.Log, api.TurnRequest{ConversationID: "n", Instructions: "x", History: []agent.Message{agent.User("go")}},
		nil, nil, nil, func(_ string, v any) {
			if e, ok := v.(agent.Event); ok && e.Type == agent.EventToolResult {
				outs = append(outs, e.Output)
			}
		})
	if len(outs) != 1 || !strings.HasPrefix(outs[0], "0\n") {
		t.Errorf("a turn without egress: %q", outs)
	}
}

// F-EGR-01 1, E1, E2, E3, E4.
func TestEgressChecks(t *testing.T) {
	on, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: &script{}, Store: &dirs{}, Egress: true})
	if err != nil {
		t.Fatal(err)
	}
	off, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: &script{}, Store: &dirs{}})
	if err != nil {
		t.Fatal(err)
	}
	egressSource := []api.Source{{Name: api.EgressSource}}
	for _, c := range []struct {
		srv     *Server
		e       *api.Egress
		sources []api.Source
		want    string
	}{
		{on, nil, nil, ""},
		{off, nil, nil, ""},
		{on, &api.Egress{Hosts: []string{"api.example.com", "*.example.org:8443"}}, nil, ""},
		{on, &api.Egress{Ask: true}, nil, ""},
		{on, &api.Egress{Hosts: []string{"api.example.com"}}, egressSource, ""},
		{off, &api.Egress{Ask: true}, nil, "this runtime has no egress"},
		{on, &api.Egress{}, nil, "want hosts, ask, or both"},
		{on, &api.Egress{Hosts: []string{"https://api.example.com"}}, nil, `host "https://api.example.com"`},
		{on, &api.Egress{Ask: true}, egressSource, `source "egress"`},
	} {
		got := c.srv.checkEgress(c.e, c.sources)
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%+v %v: %q, want %q", c.e, c.sources, got, c.want)
		}
	}
}

// Node, Python and git go through the proxy from the variables alone.
// F-EGR-01 3.
func TestEgressClients(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{
		`$ node -e 'fetch("http://listed.example.com/node").then(r => r.text()).then(t => process.stdout.write(t))'`,
		`$ python3 -c 'import urllib.request; print(urllib.request.urlopen("http://listed.example.com/python").read().decode(), end="")'`,
		"done",
	}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Egress: true, EgressDial: egressHosts(t)})
	if err != nil {
		t.Fatal(err)
	}
	var outs []string
	res := srv.run(t.Context(), srv.cfg.Log, api.TurnRequest{
		ConversationID: "k", Instructions: "x", History: []agent.Message{agent.User("go")},
		Egress: &api.Egress{Hosts: []string{"listed.example.com"}},
	}, nil, nil, nil, func(_ string, v any) {
		if e, ok := v.(agent.Event); ok && e.Type == agent.EventToolResult {
			outs = append(outs, e.Output)
		}
	})
	if res.Error != "" || len(outs) != 2 {
		t.Fatalf("%+v %q", res, outs)
	}
	for i, want := range []string{"hello from listed.example.com/node", "hello from listed.example.com/python"} {
		if !strings.Contains(outs[i], want) {
			t.Errorf("result %d: %q", i+1, outs[i])
		}
	}
}

// A turn's proxy that cannot open its socket fails the turn.
// F-EGR-01 E5.
func TestEgressSocketFails(t *testing.T) {
	e := newEgressTurn(&api.Egress{Ask: true}, nil, nil, func() []string { return nil }, slog.Default())
	if _, err := e.serve(t.Context(), filepath.Join(t.TempDir(), "gone"), nil); err == nil {
		t.Fatal("the proxy served on a directory that does not exist")
	}
}

// A connection waits for the ask already open about its host, and is
// refused if the turn ends first; a host refused with no one to ask stays
// refused for the turn.
// F-EGR-02 A2, A3, E4, E8.
func TestEgressDecide(t *testing.T) {
	e := newEgressTurn(&api.Egress{Hosts: []string{"listed.example.com"}, Ask: true}, nil, nil, func() []string { return nil }, slog.Default())
	if d := e.decide(t.Context(), "listed.example.com", 443); d.Verdict != egress.Listed {
		t.Errorf("listed: %+v", d)
	}
	e.asking["asked.example.com:443"] = make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	go cancel()
	if d := e.decide(ctx, "asked.example.com", 443); d.Verdict != egress.Refused || d.Reason != msgEgressTurnEnded {
		t.Errorf("waiting on an ask when the turn ends: %+v", d)
	}
	for range 2 {
		if d := e.decide(t.Context(), "other.example.com", 443); d.Verdict != egress.Refused || d.Reason != msgEgressNotListed {
			t.Errorf("no caller to ask: %+v", d)
		}
	}
	if len(e.decided) != 1 {
		t.Errorf("decided %v", e.decided)
	}
}

// An allowed host is asked about again once the turn holds a secret it
// did not hold when it was allowed; an answer given with that secret, or
// a decline, holds.
// F-EGR-02 A2, A5.
func TestEgressNewSecret(t *testing.T) {
	names := []string{"KEY"}
	e := newEgressTurn(&api.Egress{Ask: true}, func() []string { return names }, nil, func() []string { return nil }, slog.Default())
	e.decided["before.example.com:443"] = decision{Verdict: egress.Asked}
	e.decided["with.example.com:443"] = decision{Verdict: egress.Asked, held: []string{"KEY"}}
	e.decided["declined.example.com:443"] = decision{Verdict: egress.Declined, Reason: "no"}
	// With no caller to ask, the stale answer's ask is refused.
	if d := e.decide(t.Context(), "before.example.com", 443); d.Verdict != egress.Refused || d.Reason != msgEgressNotListed {
		t.Errorf("allowed before the secret: %+v", d)
	}
	if d := e.decide(t.Context(), "with.example.com", 443); d.Verdict != egress.Asked {
		t.Errorf("allowed with the secret: %+v", d)
	}
	if d := e.decide(t.Context(), "declined.example.com", 443); d.Verdict != egress.Declined {
		t.Errorf("declined before the secret: %+v", d)
	}
	names = nil
	e.decided["fewer.example.com:443"] = decision{Verdict: egress.Asked, held: []string{"KEY"}}
	if d := e.decide(t.Context(), "fewer.example.com", 443); d.Verdict != egress.Asked {
		t.Errorf("allowed with a secret the turn no longer holds: %+v", d)
	}
}

// Lines no bash result took come as a notice before the next model call,
// and not after an answer that nothing follows.
// F-EGR-03 A1, E1.
func TestEgressNotices(t *testing.T) {
	e := newEgressTurn(&api.Egress{Ask: true}, nil, nil, func() []string { return nil }, slog.Default())
	e.done(egress.Conn{Host: "a.example.com", Port: 8443, Verdict: egress.Refused, Reason: msgEgressNotListed})
	between := withEgressNotices(func(context.Context, bool) ([]agent.Message, bool) { return nil, false }, e)
	if add, _ := between(t.Context(), true); len(add) != 0 {
		t.Errorf("after an answer: %+v", add)
	}
	add, _ := between(t.Context(), false)
	if len(add) != 1 || !add[0].Notice || add[0].Content != "[egress: a.example.com:8443 was refused: "+msgEgressNotListed+"]" {
		t.Errorf("before the next call: %+v", add)
	}
}

// A bash call that returns an error leaves the lines for the notice, so
// the model still reads which host was not let through.
// F-EGR-03 A2.
func TestEgressLinesAfterError(t *testing.T) {
	e := newEgressTurn(&api.Egress{Ask: true}, nil, nil, func() []string { return nil }, slog.Default())
	tools := withEgressLines([]agent.Tool{{Name: toolBash, Run: func(context.Context, string) (string, error) {
		e.done(egress.Conn{Host: "a.example.com", Port: 443, Verdict: egress.Refused, Reason: msgEgressNotListed})
		return "", errors.New("the sandbox is gone")
	}}}, e)
	if _, err := tools[0].Run(t.Context(), "{}"); err == nil {
		t.Fatal("no error")
	}
	between := withEgressNotices(func(context.Context, bool) ([]agent.Message, bool) { return nil, false }, e)
	if add, _ := between(t.Context(), false); len(add) != 1 || !strings.Contains(add[0].Content, "a.example.com was refused") {
		t.Errorf("the lines were dropped: %+v", add)
	}
}

// An ask whose call fails refuses the connection without an answer, so the
// next connection to the host asks again.
// F-EGR-02 E7.
func TestEgressAskFails(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ curl -sSk https://x.example.com/a", "$ curl -sSk https://x.example.com/b", "done"}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Egress: true, EgressDial: egressHosts(t)})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	var mu sync.Mutex
	asks := 0
	ask := client.Egress(func(context.Context, api.EgressAsk) error {
		mu.Lock()
		defer mu.Unlock()
		asks++
		if asks == 1 {
			return errors.New("the console is offline")
		}
		return nil
	})
	events, res := start(t, hs.URL, api.TurnRequest{
		ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")},
		Egress: &api.Egress{Ask: true},
	}, ask)
	if res.Error != "" {
		t.Fatal(res.Error)
	}
	var outs []string
	for _, e := range events {
		if e.Type == agent.EventToolResult {
			outs = append(outs, e.Output)
		}
	}
	if len(outs) != 2 || !strings.Contains(outs[0], "[egress: x.example.com was refused: the user could not be asked: the console is offline]") ||
		!strings.Contains(outs[1], "hello from x.example.com/b") || asks != 2 {
		t.Errorf("asked %d times: %q", asks, outs)
	}
}
