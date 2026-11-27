package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopnexus/agent"
	"github.com/shopnexus/agent/sandbox"
)

func TestMain(m *testing.M) {
	sandbox.MaybeSupervise()
	os.Exit(m.Run())
}

// script is a fake model: each call answers with the next step, a bash
// command ("$ ...") or a final answer.
type script struct {
	mu    sync.Mutex
	steps []string
	reqs  []agent.Request
	wait  chan struct{} // when set, a call waits for it
}

func (m *script) Stream(ctx context.Context, req agent.Request, delta func(agent.Delta)) (agent.Response, error) {
	if m.wait != nil {
		select {
		case <-m.wait:
		case <-ctx.Done():
			return agent.Response{}, ctx.Err()
		}
	}
	m.mu.Lock()
	n := len(m.reqs)
	m.reqs = append(m.reqs, req)
	m.mu.Unlock()
	step := m.steps[min(n, len(m.steps)-1)]
	if cmd, ok := strings.CutPrefix(step, "$ "); ok {
		input, _ := json.Marshal(map[string]string{"command": cmd})
		return agent.Response{Message: agent.Message{ToolCalls: []agent.ToolCall{{ID: fmt.Sprint("call_", n), Name: "bash", Input: string(input)}}}}, nil
	}
	delta(agent.Delta{Text: step})
	return agent.Response{Message: agent.Message{Content: step}}, nil
}

// dirs is a Workspaces on local disk.
type dirs struct {
	root  string
	mu    sync.Mutex
	saved []string
}

func (d *dirs) Open(_ context.Context, id string) (string, error) {
	dir := filepath.Join(d.root, id)
	return dir, os.MkdirAll(dir, 0o755)
}

func (d *dirs) Save(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.saved = append(d.saved, id)
	return nil
}

type event struct {
	name string
	data string
}

func post(t *testing.T, url, key string, body any) (*http.Response, []event) {
	t.Helper()
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, url+"/v1/turns", strings.NewReader(string(data)))
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var events []event
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(nil, 1<<20)
	var e event
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			e.name = line[7:]
		case strings.HasPrefix(line, "data: "):
			e.data = line[6:]
		case line == "":
			events = append(events, e)
			e = event{}
		}
	}
	return resp, events
}

func setup(t *testing.T, m *script) (*httptest.Server, *dirs) {
	t.Helper()
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"path":%q}`, r.URL.Path)
	}))
	t.Cleanup(server.Close)
	mirror, _ := net.Listen("tcp", "127.0.0.1:0")
	go http.Serve(mirror, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "registry "+r.URL.Path) }))
	t.Cleanup(func() { mirror.Close() })

	ws := &dirs{root: t.TempDir()}
	srv, err := New(Config{
		Model: m, Store: ws, Key: "k", ServerURL: server.URL,
		Mirrors: []Mirror{{Name: "npm", Port: 4873, Upstream: mirror.Addr().String(), Env: map[string]string{"npm_config_registry": "http://127.0.0.1:4873/"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	t.Cleanup(hs.Close)
	return hs, ws
}

func TestTurn(t *testing.T) {
	m := &script{steps: []string{
		"$ echo hello > note.txt && cat note.txt",
		`$ curl -s --unix-socket "$SHOPNEXUS_SOCKET" http://shopnexus/api/v1/orders`,
		`$ curl -s "${npm_config_registry}left-pad"`,
		"$ env | grep -c -i token; true",
		"Done.",
	}}
	hs, ws := setup(t, m)
	resp, events := post(t, hs.URL, "k", TurnRequest{
		ConversationID: "conv-1",
		Instructions:   "You are the console assistant.",
		History:        []agent.Message{{Role: agent.RoleUser, Context: "staff: Lan", Content: "go"}},
		Token:          "turn-token",
	})
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	last := events[len(events)-1]
	var res TurnResult
	if last.name != "result" || json.Unmarshal([]byte(last.data), &res) != nil {
		t.Fatalf("last event %+v", last)
	}
	if res.Stop != agent.StopDone || res.Error != "" || len(res.Messages) != 9 {
		t.Fatalf("result %+v", res)
	}
	outputs := []string{}
	for _, msg := range res.Messages {
		if msg.Role == agent.RoleTool {
			outputs = append(outputs, msg.Content)
		}
	}
	want := []string{"hello\n[exit code 0]", `{"path":"/api/v1/orders"}` + "\n[exit code 0]", "registry /left-pad\n[exit code 0]", "0\n[exit code 0]"}
	if strings.Join(outputs, "|") != strings.Join(want, "|") {
		t.Fatalf("outputs\n%q\nwant\n%q", outputs, want)
	}
	if data, _ := os.ReadFile(filepath.Join(ws.root, "conv-1/note.txt")); string(data) != "hello\n" {
		t.Fatalf("workspace file %q", data)
	}
	if len(ws.saved) != 1 {
		t.Fatalf("saved %v", ws.saved)
	}
	sys := m.reqs[0].System
	if !strings.HasPrefix(sys, "You are the console assistant.\n\n<harness>") || !strings.Contains(sys, "shopnexus help <command>") || !strings.Contains(sys, "from a package proxy") {
		t.Fatalf("system prompt:\n%s", sys)
	}
	if first := m.reqs[0].Messages[0].Content; first != "<context>\nstaff: Lan\n</context>\n\ngo" {
		t.Fatalf("first message %q", first)
	}
	var types []string
	for _, e := range events {
		types = append(types, e.name)
	}
	if got := strings.Join(types, " "); !strings.HasPrefix(got, "tool_call tool_result step tool_call") || !strings.HasSuffix(got, "text step result") {
		t.Fatalf("events %s", got)
	}
}

func TestBrokerAddsToken(t *testing.T) {
	var got http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.Header.Clone() }))
	defer server.Close()
	m := &script{steps: []string{`$ curl -s -H "Authorization: Bearer forged" -H "Cookie: s=1" --unix-socket "$SHOPNEXUS_SOCKET" http://x/api`, "ok"}}
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	srv, _ := New(Config{Model: m, Store: &dirs{root: t.TempDir()}, ServerURL: server.URL})
	hs := httptest.NewServer(srv)
	defer hs.Close()
	post(t, hs.URL, "", TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Token: "real"})
	if got.Get("Authorization") != "Bearer real" || got.Get("Cookie") != "" || got.Get("X-Agent-Conversation") != "c" {
		t.Fatalf("headers %v", got)
	}
}

func TestRequests(t *testing.T) {
	m := &script{steps: []string{"ok"}, wait: make(chan struct{})}
	hs, _ := setup(t, m)
	good := TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Token: "t"}
	for name, c := range map[string]struct {
		key  string
		req  TurnRequest
		code int
	}{
		"bad key":         {"nope", good, 401},
		"no instructions": {"k", TurnRequest{ConversationID: "c", History: good.History, Token: "t"}, 400},
		"no history":      {"k", TurnRequest{ConversationID: "c", Instructions: "x", Token: "t"}, 400},
		"no token":        {"k", TurnRequest{ConversationID: "c", Instructions: "x", History: good.History}, 400},
		"ends with assistant": {"k", TurnRequest{ConversationID: "c", Instructions: "x", Token: "t",
			History: []agent.Message{agent.User("q"), {Role: agent.RoleAssistant, Content: "a"}}}, 400},
	} {
		if resp, _ := post(t, hs.URL, c.key, c.req); resp.StatusCode != c.code {
			t.Errorf("%s: status %d", name, resp.StatusCode)
		}
	}

	// A second turn in the same conversation while one runs: 409.
	done := make(chan []event)
	go func() { _, ev := post(t, hs.URL, "k", good); done <- ev }()
	time.Sleep(300 * time.Millisecond)
	if resp, _ := post(t, hs.URL, "k", good); resp.StatusCode != 409 {
		t.Errorf("concurrent turn: %d", resp.StatusCode)
	}
	close(m.wait)
	if ev := <-done; ev[len(ev)-1].name != "result" {
		t.Errorf("first turn: %+v", ev)
	}
}

func TestDeadline(t *testing.T) {
	m := &script{steps: []string{"$ sleep 30", "never"}}
	hs, ws := setup(t, m)
	start := time.Now()
	_, events := post(t, hs.URL, "k", TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Token: "t", Deadline: time.Now().Add(time.Second)})
	var res TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)
	if res.Stop != agent.StopDeadline || len(res.Messages) != 2 || res.Messages[1].Content != "[killed: the turn ended]" || time.Since(start) > 10*time.Second {
		t.Fatalf("result %+v after %s", res, time.Since(start))
	}
	if len(ws.saved) != 1 {
		t.Fatal("workspace not saved after the deadline")
	}
}

func TestModelPerTurn(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	var got []string
	var mu sync.Mutex
	newModel := func(model, key string) agent.Model {
		mu.Lock()
		got = append(got, model+"/"+key)
		mu.Unlock()
		return &script{steps: []string{"ok"}}
	}
	srv, _ := New(Config{NewModel: newModel, Store: &dirs{root: t.TempDir()}})
	hs := httptest.NewServer(srv)
	defer hs.Close()
	turn := TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}
	if resp, _ := post(t, hs.URL, "", turn); resp.StatusCode != 400 {
		t.Fatalf("no model, no default: %d", resp.StatusCode)
	}
	turn.Model, turn.ModelKey = "console-agent", "sk-bf-staff"
	if _, ev := post(t, hs.URL, "", turn); ev[len(ev)-1].name != "result" || strings.Join(got, ",") != "console-agent/sk-bf-staff" {
		t.Fatalf("events %v, models %v", ev, got)
	}
}

func control(t *testing.T, url, conversation, action string, body ControlRequest) int {
	t.Helper()
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, url+"/v1/turns/"+conversation+"/"+action, strings.NewReader(string(data)))
	req.Header.Set("Authorization", "Bearer k")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// Pause lets the running command finish; a steer joins before the next
// model call; stop kills the command at once; a control for another turn
// is 404.
func TestControls(t *testing.T) {
	turn := func(t *testing.T, hs *httptest.Server, steps func(), conv string) TurnResult {
		done := make(chan []event)
		go func() {
			_, events := post(t, hs.URL, "k", TurnRequest{ConversationID: conv, TurnID: "t1", Instructions: "x", History: []agent.Message{agent.User("go")}, Token: "t"})
			done <- events
		}()
		time.Sleep(500 * time.Millisecond) // the first command is running
		steps()
		events := <-done
		var res TurnResult
		json.Unmarshal([]byte(events[len(events)-1].data), &res)
		return res
	}

	t.Run("pause", func(t *testing.T) {
		m := &script{steps: []string{"$ sleep 1.5; echo slept", "$ echo two", "never"}}
		hs, _ := setup(t, m)
		res := turn(t, hs, func() {
			if code := control(t, hs.URL, "c", "pause", ControlRequest{TurnID: "other"}); code != http.StatusNotFound {
				t.Errorf("pause of another turn: %d", code)
			}
			if code := control(t, hs.URL, "c", "steer", ControlRequest{TurnID: "t1", Content: "only shipped"}); code != http.StatusNoContent {
				t.Errorf("steer: %d", code)
			}
			if code := control(t, hs.URL, "c", "pause", ControlRequest{TurnID: "t1"}); code != http.StatusNoContent {
				t.Errorf("pause: %d", code)
			}
		}, "c")
		if res.Stop != agent.StopPaused || len(res.Messages) != 3 || res.Messages[1].Content != "slept\n[exit code 0]" ||
			res.Messages[2].Role != agent.RoleUser || res.Messages[2].Content != "only shipped" {
			t.Fatalf("result %+v", res)
		}
		if len(m.reqs) != 1 {
			t.Fatalf("%d model calls after a pause; want 1", len(m.reqs))
		}
	})

	t.Run("stop", func(t *testing.T) {
		m := &script{steps: []string{"$ sleep 30", "never"}}
		hs, _ := setup(t, m)
		start := time.Now()
		res := turn(t, hs, func() {
			if code := control(t, hs.URL, "c", "stop", ControlRequest{TurnID: "t1"}); code != http.StatusNoContent {
				t.Errorf("stop: %d", code)
			}
		}, "c")
		if res.Stop != agent.StopStopped || len(res.Messages) != 2 || res.Messages[1].Content != "[killed: a staff member stopped the turn]" ||
			time.Since(start) > 10*time.Second {
			t.Fatalf("result %+v after %s", res, time.Since(start))
		}
		if code := control(t, hs.URL, "c", "stop", ControlRequest{TurnID: "t1"}); code != http.StatusNotFound {
			t.Fatalf("stop after the turn ended: %d", code)
		}
	})

	// The turn is closed once the model answered with no steer waiting,
	// though its stream has not ended yet.
	t.Run("closed", func(t *testing.T) {
		r := &running{turnID: "t1"}
		if add, _ := r.between(true); len(add) != 0 || !r.closed {
			t.Fatalf("closed %v after an answer", r.closed)
		}
	})
}
