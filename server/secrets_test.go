package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/sandbox"
)

const testSecret = "sk_live_51HxQ2eK9aBcDeFgHiJkLmNoP"

// F-SEC-01 E1.
func TestSecretChecks(t *testing.T) {
	long := strings.Repeat("x", api.MaxSecretBytes+1)
	many := make([]api.Secret, api.MaxSecrets+1)
	for i := range many {
		many[i] = api.Secret{Name: "K" + strings.Repeat("A", i), Value: testSecret}
	}
	for _, c := range []struct {
		secrets []api.Secret
		want    string
	}{
		{nil, ""},
		{[]api.Secret{{Name: "STRIPE_KEY", Value: testSecret}, {Name: "_DB2", Value: "12345678"}}, ""},
		{[]api.Secret{{Name: "stripe_key", Value: testSecret}}, "a name is"},
		{[]api.Secret{{Name: "2KEY", Value: testSecret}}, "a name is"},
		{[]api.Secret{{Name: "KEY", Value: testSecret}, {Name: "KEY", Value: testSecret}}, "named twice"},
		{[]api.Secret{{Name: "PATH", Value: testSecret}}, "den sets"},
		{[]api.Secret{{Name: "HTTPS_PROXY", Value: testSecret}}, "den sets"},
		{[]api.Secret{{Name: "PIP_INDEX_URL", Value: testSecret}}, "den sets"},
		{[]api.Secret{{Name: "LD_PRELOAD", Value: testSecret}}, "den sets"},
		{[]api.Secret{{Name: "KEY", Value: "short"}}, "5 bytes"},
		{[]api.Secret{{Name: "KEY", Value: long}}, "want 8 to 4096"},
		{many, "more than 20"},
	} {
		got := checkSecrets(c.secrets)
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%v: %q, want %q", c.secrets, got, c.want)
		}
	}
}

// A turn's commands have its secrets in their environment and can send
// them; the model, the turn's events and its result see a mark instead,
// whole or cut. On a turn with secrets, "*" counts for no host: the host
// is asked of the caller, with the secrets' names.
func TestSecrets(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	var mu sync.Mutex
	var gotHeader string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotHeader = r.Header.Get("Authorization")
		mu.Unlock()
		_, _ = io.WriteString(w, "you sent "+r.Header.Get("Authorization")+"\n")
	})
	api1 := httptest.NewServer(h)
	defer api1.Close()
	dial := func(ctx context.Context, _ string, _ int) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", api1.Listener.Addr().String())
	}
	m := &script{steps: []string{
		`$ echo "key=$STRIPE_KEY"; printf '%s\n' "${STRIPE_KEY:0:20}"`,
		`$ curl -sS http://api.example.com/v1 -H "Authorization: Bearer $STRIPE_KEY"`,
		"done",
	}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Egress: true, EgressDial: dial})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	var asked []api.EgressAsk
	ask := client.Egress(func(_ context.Context, a api.EgressAsk) error {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, a)
		return nil
	})
	events, res := start(t, hs.URL, api.TurnRequest{
		ConversationID: "s", Instructions: "x", History: []agent.Message{agent.User("test my key")},
		Egress:  &api.Egress{Hosts: []string{"*"}, Ask: true},
		Secrets: []api.Secret{{Name: "STRIPE_KEY", Value: testSecret}},
	}, ask)
	if res.Error != "" {
		t.Fatal(res.Error)
	}
	if gotHeader != "Bearer "+testSecret {
		t.Errorf("the API got %q", gotHeader)
	}
	if len(asked) != 1 || asked[0].Host != "api.example.com" || len(asked[0].Secrets) != 1 || asked[0].Secrets[0] != "STRIPE_KEY" {
		t.Errorf("asked %+v", asked)
	}
	var outs []string
	for _, e := range events {
		if e.Type == agent.EventToolResult {
			outs = append(outs, e.Output)
		}
		for _, s := range []string{e.Output, e.Input, e.Delta} {
			if strings.Contains(s, testSecret[:12]) {
				t.Errorf("event %s holds the secret: %q", e.Type, s)
			}
		}
	}
	if len(outs) != 2 || !strings.Contains(outs[0], "key=[hidden: STRIPE_KEY]\n[hidden: STRIPE_KEY]\n") ||
		!strings.Contains(outs[1], "you sent Bearer [hidden: STRIPE_KEY]") {
		t.Errorf("results %q", outs)
	}
	for _, msg := range res.Messages {
		if strings.Contains(msg.Content, testSecret[:12]) {
			t.Errorf("result holds the secret: %q", msg.Content)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if sys := m.reqs[0].System; !strings.Contains(sys, "<secrets>") || !strings.Contains(sys, "STRIPE_KEY") || strings.Contains(sys, testSecret) {
		t.Errorf("system prompt: %q", sys[max(0, len(sys)-600):])
	}
	for i, req := range m.reqs {
		for _, msg := range req.Messages {
			if strings.Contains(msg.Content, testSecret[:12]) {
				t.Errorf("request %d holds the secret", i)
			}
		}
	}
}

// The long outputs saved in the workspace are masked before it is saved;
// a link the sandbox made is not followed.
func TestMaskSaved(t *testing.T) {
	ws := t.TempDir()
	out := filepath.Join(ws, strings.TrimPrefix(sandbox.OutDir, sandbox.Workspace+"/"))
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	for path, data := range map[string]string{
		filepath.Join(out, "bash.txt"): "line " + testSecret + "\n",
		filepath.Join(out, "none.txt"): "nothing\n",
		outside:                        testSecret,
	} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(out, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := maskSaved(ws, agent.NewMasker(map[string]string{"STRIPE_KEY": testSecret})); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		filepath.Join(out, "bash.txt"): "line [hidden: STRIPE_KEY]\n",
		filepath.Join(out, "none.txt"): "nothing\n",
		outside:                        testSecret,
	} {
		if b, _ := os.ReadFile(path); string(b) != want {
			t.Errorf("%s: %q, want %q", path, b, want)
		}
	}
	if err := maskSaved(t.TempDir(), agent.NewMasker(map[string]string{"K": testSecret})); err != nil {
		t.Errorf("no saved output: %v", err)
	}
}

// A subagent's commands have the turn's secrets, and what it reads, what
// its steps stream and the answer the turn reads are masked.
func TestSecretsSubagent(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	parent := &script{steps: []string{"$ agent-run 'Check the key'", "Checked."}}
	subagent := &script{steps: []string{`$ echo "it is $STRIPE_KEY"`, "The key is " + testSecret}}
	root := t.TempDir()
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: parent, SubagentModel: subagent, Subagent: SubagentTask, Store: &dirs{root: root}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	events, res := start(t, hs.URL, api.TurnRequest{
		ConversationID: "c", Instructions: "x", Subagents: &api.Subagents{}, History: []agent.Message{agent.User("go")},
		Secrets: []api.Secret{{Name: "STRIPE_KEY", Value: testSecret}},
	})
	if res.Stop != agent.StopDone || res.Error != "" {
		t.Fatalf("stop %q, error %q", res.Stop, res.Error)
	}
	reqs := subagent.requestsSoFar()
	if len(reqs) < 2 || !strings.Contains(reqs[0].System, "<secrets>") {
		t.Fatal("the subagent's system prompt has no secrets section")
	}
	if got := toolResults(reqs[1].Messages); len(got) != 1 || !strings.HasPrefix(got[0], "it is [hidden: STRIPE_KEY]") {
		t.Errorf("the subagent read %q", got)
	}
	for _, e := range events {
		for _, m := range e.Messages {
			if strings.Contains(m.Content, testSecret[:12]) {
				t.Errorf("event %s holds the secret: %q", e.Type, m.Content)
			}
		}
		if strings.Contains(e.Output, testSecret[:12]) {
			t.Errorf("event %s holds the secret: %q", e.Type, e.Output)
		}
	}
	if n := notices(res.Messages); len(n) != 1 || !strings.Contains(n[0], "The key is [hidden: STRIPE_KEY]") {
		t.Errorf("notices: %q", n)
	}
}
