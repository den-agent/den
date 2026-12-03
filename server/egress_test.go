package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/client"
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
	srv, err := New(Config{Model: m, Store: &dirs{root: t.TempDir()}, Egress: true, EgressDial: egressHosts(t)})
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
func TestEgressRefused(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{
		"$ curl -sS https://other.example.com/",
		"$ curl -sS http://10.1.2.3/",
		"done",
	}}
	srv, err := New(Config{Model: m, Store: &dirs{root: t.TempDir()}, Egress: true})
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
	srv2, err := New(Config{Model: m2, Store: &dirs{root: t.TempDir()}, Egress: true})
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

func TestEgressChecks(t *testing.T) {
	on, err := New(Config{Model: &script{}, Store: &dirs{}, Egress: true})
	if err != nil {
		t.Fatal(err)
	}
	off, err := New(Config{Model: &script{}, Store: &dirs{}})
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
func TestEgressClients(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{
		`$ node -e 'fetch("http://listed.example.com/node").then(r => r.text()).then(t => process.stdout.write(t))'`,
		`$ python3 -c 'import urllib.request; print(urllib.request.urlopen("http://listed.example.com/python").read().decode(), end="")'`,
		"done",
	}}
	srv, err := New(Config{Model: m, Store: &dirs{root: t.TempDir()}, Egress: true, EgressDial: egressHosts(t)})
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
