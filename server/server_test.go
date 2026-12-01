package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/sandbox"
	"github.com/den-agent/harness/skills"
	"github.com/den-agent/harness/source"
)

// toolCommand is the path of agent-tool, built for the tests and mounted
// into their sandboxes at the same path.
var toolCommand string

func TestMain(m *testing.M) {
	sandbox.MaybeSupervise()
	dir, err := os.MkdirTemp("", "agent-tool-")
	if err != nil {
		panic(err)
	}
	toolCommand = filepath.Join(dir, "agent-tool")
	build := exec.Command("go", "build", "-o", toolCommand, "../cmd/agent-tool")
	build.Env, build.Stderr = append(os.Environ(), "CGO_ENABLED=0"), os.Stderr
	if err := build.Run(); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// operations is what the fake server lists for a turn: one read operation,
// and one whose response does not match its output schema.
const operations = `{"operations": [
 {"name": "listOrders", "method": "GET", "path": "/v1/orders", "summary": "List orders.", "approval": false,
  "parameters": [{"name": "limit", "in": "query", "required": false, "schema": {"type": "integer"}}],
  "output": {"type": "object", "required": ["uri"], "properties": {"uri": {"type": "string"}}}},
 {"name": "getBroken", "method": "GET", "path": "/v1/broken", "summary": "Answer wrongly.", "approval": false, "parameters": [],
  "output": {"type": "object", "required": ["id"], "properties": {"id": {"type": "string"}}}},
 {"name": "closeTicket", "method": "POST", "path": "/v1/close", "summary": "Close a ticket.", "approval": false, "parameters": [],
  "output": {"type": "object", "required": ["id"], "properties": {"id": {"type": "string"}}}}
]}`

// fakeServer stands in for the API. It lists operations and answers any
// other call with the URI that was called. It keeps the headers of the last
// call.
func fakeServer(t *testing.T) (hs *httptest.Server, lastHeader func() http.Header) {
	t.Helper()
	var mu sync.Mutex
	var last http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		last = r.Header.Clone()
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/console/agent/operations":
			fmt.Fprint(w, operations)
			return
		case "/v1/close":
			w.WriteHeader(http.StatusNoContent) // done, with no body, though a body has a schema
			return
		}
		fmt.Fprintf(w, `{"uri":%q}`, r.URL.RequestURI())
	}))
	t.Cleanup(server.Close)
	return server, func() http.Header { mu.Lock(); defer mu.Unlock(); return last }
}

// shopnexus returns the API at server as the shopnexus source, built the
// same way cmd/agent builds it.
func shopnexus(server string) Source {
	return Source{Name: "shopnexus", Token: true, Open: func(t TurnRequest) source.Source {
		base, _ := url.Parse(server)
		h := http.Header{}
		h.Set("Authorization", "Bearer "+t.Token)
		h.Set("X-Agent-Conversation", t.ConversationID)
		return &source.HTTP{Base: base, List: source.Catalog("/v1/console/agent/operations"), Header: h}
	}}
}

// withTools returns cfg with the fake server as a source and agent-tool
// mounted.
func withTools(cfg Config, server string) Config {
	cfg.Sources = []Source{shopnexus(server)}
	cfg.ToolCommand = toolCommand
	cfg.Sandbox.ReadOnly = append(cfg.Sandbox.ReadOnly, filepath.Dir(toolCommand))
	return cfg
}

// script is a fake model. Each call answers with the next step, which is
// either a bash command ("$ ...") or a final answer.
type script struct {
	mu    sync.Mutex
	steps []string
	reqs  []agent.Request
	wait  chan struct{} // if set, each call waits for it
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

// dirs is a Workspaces implementation on local disk.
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

func post(t *testing.T, base, key string, body any) (resp *http.Response, events []event) {
	t.Helper()
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, base+"/v1/turns", strings.NewReader(string(data)))
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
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
		case line == "" && e != (event{}):
			events = append(events, e)
			e = event{}
		default:
		}
	}
	return resp, events
}

func setup(t *testing.T, m *script) (*httptest.Server, *dirs) {
	t.Helper()
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	server, _ := fakeServer(t)
	mirror, _ := net.Listen("tcp", "127.0.0.1:0")
	go http.Serve(mirror, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "registry "+r.URL.Path) }))
	t.Cleanup(func() { mirror.Close() })

	ws := &dirs{root: t.TempDir()}
	srv, err := New(withTools(Config{
		Model: m, Store: ws, Key: "k",
		PackageProxy: mirror.Addr().String(),
	}, server.URL))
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
		"$ shopnexus listOrders limit=2",
		"$ shopnexus listOrders limit=two",
		"$ shopnexus getBroken",
		"$ shopnexus closeTicket",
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
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	last := events[len(events)-1]
	var res TurnResult
	if last.name != "result" || json.Unmarshal([]byte(last.data), &res) != nil {
		t.Fatalf("last event %+v", last)
	}
	if res.Stop != agent.StopDone || res.Error != "" || len(res.Messages) != 15 {
		t.Fatalf("result %+v", res)
	}
	outputs := []string{}
	for _, msg := range res.Messages {
		if msg.Role == agent.RoleTool {
			outputs = append(outputs, msg.Content)
		}
	}
	want := []string{
		"hello\n[exit code 0]",
		`{"uri":"/v1/orders?limit=2"}` + "\n[exit code 0]",
		`invalid input for listOrders: field "limit": got string, want integer` + "\n[exit code 1]",
		`shopnexus getBroken answered with a result that breaks its output schema, a fault in the tool rather than in your call: missing property 'id'` + "\n[exit code 1]",
		"ok\n[exit code 0]",
		"registry /npm/left-pad\n[exit code 0]",
		"0\n[exit code 0]",
	}
	if strings.Join(outputs, "|") != strings.Join(want, "|") {
		t.Fatalf("outputs\n%q\nwant\n%q", outputs, want)
	}
	if data, _ := os.ReadFile(filepath.Join(ws.root, "conv-1", "note.txt")); string(data) != "hello\n" {
		t.Fatalf("workspace file %q", data)
	}
	if len(ws.saved) != 1 {
		t.Fatalf("saved %v", ws.saved)
	}
	sys := m.reqs[0].System
	if !strings.HasPrefix(sys, "You are the console assistant.\n\n<harness>") || !strings.Contains(sys, "\n\n<tools>\n") || !strings.Contains(sys, "\nshopnexus\n- closeTicket → {id}: Close a ticket.\n- getBroken → {id}: Answer wrongly.\n- listOrders limit? → {uri}: List orders.\n</tools>") || strings.Contains(sys, "[approval]") || !strings.Contains(sys, "from a package proxy") {
		t.Fatalf("system prompt:\n%s", sys)
	}
	if first := m.reqs[0].Messages[0].Content; first != "<context>\nstaff: Lan\n</context>\n\ngo" {
		t.Fatalf("first message %q", first)
	}
	types := make([]string, 0, len(events))
	for _, e := range events {
		types = append(types, e.name)
	}
	if got := strings.Join(types, " "); !strings.HasPrefix(got, "tool_call tool_result step tool_call") || !strings.HasSuffix(got, "text step result") {
		t.Fatalf("events %s", got)
	}
}

// The broker adds the turn's token, so the sandbox never sees it.
func TestBrokerAddsToken(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	server, last := fakeServer(t)
	m := &script{steps: []string{"$ shopnexus listOrders; env | grep -c real; true", "ok"}}
	srv, err := New(withTools(Config{Model: m, Store: &dirs{root: t.TempDir()}}, server.URL))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	_, events := post(t, hs.URL, "", TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Token: "real"})
	if got := last(); got.Get("Authorization") != "Bearer real" || got.Get("X-Agent-Conversation") != "c" {
		t.Fatalf("headers %v", got)
	}
	var res TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)
	if len(res.Messages) < 3 || res.Messages[1].Content != `{"uri":"/v1/orders"}`+"\n0\n[exit code 0]" {
		t.Fatalf("messages %+v", res.Messages)
	}
}

// A source whose tools cannot be listed is down for the turn: the turn
// runs with the other sources, the tools section says it is down, and a
// call to it fails with the same words.
func TestSourceDown(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	server, _ := fakeServer(t)
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream down\n<html>...</html>", http.StatusBadGateway)
	}))
	defer broken.Close()
	m := &script{steps: []string{"$ crm listContacts; shopnexus listOrders", "ok"}}
	cfg := withTools(Config{Model: m, Store: &dirs{root: t.TempDir()}}, server.URL)
	cfg.Sources = append(cfg.Sources, Source{Name: "crm", Open: func(TurnRequest) source.Source {
		base, _ := url.Parse(broken.URL)
		return &source.HTTP{Base: base, List: source.Catalog("/catalog")}
	}})
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	_, events := post(t, hs.URL, "", TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Token: "real"})
	var res TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)
	if res.Error != "" || len(res.Messages) < 3 {
		t.Fatalf("result %+v", res)
	}
	down := "`crm` is unavailable in this turn: listing its tools failed (list the tools: 502 Bad Gateway: upstream down), so every call to it fails. Tell the user what you could not do without it."
	if sys := m.reqs[0].System; !strings.Contains(sys, "\n- listOrders limit?") || !strings.Contains(sys, "\n\n"+down+"\n</tools>") {
		t.Fatalf("tools section:\n%s", sys)
	}
	if got := res.Messages[1].Content; got != down+"\n"+`{"uri":"/v1/orders"}`+"\n[exit code 0]" {
		t.Fatalf("result:\n%s", got)
	}
}

// A source with an invalid name, or one named after a command the sandbox
// already has, is refused.
func TestSourceNames(t *testing.T) {
	for _, name := range []string{"bash", "Shop", "a/b", "agent-tool", ""} {
		if _, err := New(Config{Model: &script{}, Store: &dirs{}, Sources: []Source{{Name: name, Open: shopnexus("").Open}}}); err == nil {
			t.Errorf("source %q accepted", name)
		}
	}
}

func TestToolChoice(t *testing.T) {
	for _, tools := range [][]string{{}, {"write", "edit"}, {"bash", "read"}} {
		if _, err := New(Config{Model: &script{}, Store: &dirs{}, Tools: tools}); err == nil {
			t.Errorf("tools %q accepted", tools)
		}
	}
	for tools, want := range map[string]string{
		"bash":            "through one tool: bash.",
		"bash edit":       "through 2 tools: bash and edit.",
		"bash write edit": "through 3 tools: bash, write and edit.",
	} {
		if got := harness(&Config{Tools: strings.Fields(tools)}); !strings.Contains(got, want) {
			t.Errorf("%s: harness does not say %q", tools, want)
		}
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
		"ends with assistant": {"k", TurnRequest{
			ConversationID: "c", Instructions: "x", Token: "t",
			History: []agent.Message{agent.User("q"), {Role: agent.RoleAssistant, Content: "a"}},
		}, 400},
		"no conversation":  {"k", TurnRequest{Instructions: "x", History: good.History, Token: "t"}, 400},
		"bad conversation": {"k", TurnRequest{ConversationID: "a/b", Instructions: "x", History: good.History, Token: "t"}, 400},
	} {
		if resp, _ := post(t, hs.URL, c.key, c.req); resp.StatusCode != c.code {
			t.Errorf("%s: status %d", name, resp.StatusCode)
		}
	}
	// Controls only under /v1/turns.
	for path, code := range map[string]int{"/foo/stop": 404, "/v1/turns/c/stop": 404, "/v1/turns/c/nope": 404, "/healthz": 200} {
		req, _ := http.NewRequest(http.MethodPost, hs.URL+path, strings.NewReader(`{"turn_id":"x"}`))
		req.Header.Set("Authorization", "Bearer k")
		if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != code {
			t.Errorf("POST %s: %v %v, want %d", path, resp.StatusCode, err, code)
		}
	}

	// A second turn in the same conversation while one is running gets a
	// 409.
	done := make(chan []event)
	go func() { _, ev := post(t, hs.URL, "k", good); done <- ev }()
	time.Sleep(300 * time.Millisecond)
	if resp, _ := post(t, hs.URL, "k", good); resp.StatusCode != http.StatusConflict {
		t.Errorf("concurrent turn: %d", resp.StatusCode)
	}
	close(m.wait)
	if ev := <-done; ev[len(ev)-1].name != "result" {
		t.Errorf("first turn: %+v", ev)
	}
}

// A quiet stream gets a comment line every keepalive, and the events are
// still whole.
func TestKeepalive(t *testing.T) {
	defer func(d time.Duration) { keepalive = d }(keepalive)
	keepalive = 50 * time.Millisecond
	m := &script{steps: []string{"$ sleep 0.3", "done"}}
	hs, _ := setup(t, m)
	data, _ := json.Marshal(TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Token: "t"})
	req, _ := http.NewRequest(http.MethodPost, hs.URL+"/v1/turns", strings.NewReader(string(data)))
	req.Header.Set("Authorization", "Bearer k")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if n := strings.Count(string(body), "\n: keepalive\n\n"); n < 3 {
		t.Fatalf("%d keepalives in\n%s", n, body)
	}
	if !strings.Contains(string(body), "\n\nevent: result\ndata: {") {
		t.Fatalf("no whole result event in\n%s", body)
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
	if resp, _ := post(t, hs.URL, "", turn); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("no model, no default: %d", resp.StatusCode)
	}
	turn.Model, turn.ModelKey = "console-agent", "sk-bf-staff"
	if _, ev := post(t, hs.URL, "", turn); ev[len(ev)-1].name != "result" || strings.Join(got, ",") != "console-agent/sk-bf-staff" {
		t.Fatalf("events %v, models %v", ev, got)
	}
}

// control sends a control to the turn in conversation "c".
func control(t *testing.T, base, action string, body ControlRequest) int {
	t.Helper()
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, base+"/v1/turns/c/"+action, strings.NewReader(string(data)))
	req.Header.Set("Authorization", "Bearer k")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// Pause lets the running command finish. A steer is added before the next
// model call. Stop kills the command at once. A control for a different
// turn gets a 404.
func TestControls(t *testing.T) {
	turn := func(t *testing.T, hs *httptest.Server, steps func(), conv string) TurnResult {
		t.Helper()
		done := make(chan []event)
		go func() {
			_, events := post(t, hs.URL, "k", TurnRequest{ConversationID: conv, TurnID: "t1", Instructions: "x", History: []agent.Message{agent.User("go")}, Token: "t"})
			done <- events
		}()
		time.Sleep(500 * time.Millisecond) // let the first command start running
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
			if code := control(t, hs.URL, "pause", ControlRequest{TurnID: "other"}); code != http.StatusNotFound {
				t.Errorf("pause of another turn: %d", code)
			}
			if code := control(t, hs.URL, "steer", ControlRequest{TurnID: "t1", Content: "only shipped"}); code != http.StatusNoContent {
				t.Errorf("steer: %d", code)
			}
			if code := control(t, hs.URL, "pause", ControlRequest{TurnID: "t1"}); code != http.StatusNoContent {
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
			if code := control(t, hs.URL, "stop", ControlRequest{TurnID: "t1"}); code != http.StatusNoContent {
				t.Errorf("stop: %d", code)
			}
		}, "c")
		if res.Stop != agent.StopStopped || len(res.Messages) != 2 || res.Messages[1].Content != "[killed: the user stopped the turn]" ||
			time.Since(start) > 10*time.Second {
			t.Fatalf("result %+v after %s", res, time.Since(start))
		}
		if code := control(t, hs.URL, "stop", ControlRequest{TurnID: "t1"}); code != http.StatusNotFound {
			t.Fatalf("stop after the turn ended: %d", code)
		}
	})

	// The turn is closed as soon as the model answers with no steer
	// waiting, even though its stream has not ended yet.
	t.Run("closed", func(t *testing.T) {
		r := &running{turnID: "t1"}
		if add, _ := r.between(true); len(add) != 0 || !r.closed {
			t.Fatalf("closed %v after an answer", r.closed)
		}
	})
}

// skillRef creates a skill with this SKILL.md and files, bundles it into
// the bundle directory bundles, which base serves, and returns its ref.
func skillRef(t *testing.T, bundles, base, name, skillMD string, files map[string]string) skills.Ref {
	t.Helper()
	dir := t.TempDir()
	files["SKILL.md"] = skillMD
	for p, content := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), []byte(content), 0o755)
	}
	var buf strings.Builder
	digest, err := skills.Bundle(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	file := strings.TrimPrefix(digest, "sha256:") + ".tar.zst"
	os.WriteFile(filepath.Join(bundles, file), []byte(buf.String()), 0o644)
	return skills.Ref{Name: name, Digest: digest, URL: base + "/" + file}
}

// A turn's skills are mounted read-only at /skills and listed in the
// system prompt. A skill that needs a missing command is left out, and so
// is one whose bundle cannot be fetched, which the result reports.
func TestSkills(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	bundles := t.TempDir()
	bucket := httptest.NewServer(http.FileServer(http.Dir(bundles)))
	defer bucket.Close()
	report := skillRef(t, bundles, bucket.URL, "report", "---\nname: report\ndescription: >\n  Monthly reports.\n  Use for reports.\n---\nRun scripts/run.sh.\n", map[string]string{"scripts/run.sh": "#!/bin/sh\necho report-ok\n"})
	gone := skillRef(t, bundles, bucket.URL, "gone", "---\nname: gone\ndescription: Needs a command.\nmetadata:\n  den-requires: no-such-command\n---\n", map[string]string{})
	m := &script{steps: []string{"$ ls /skills && /skills/report/scripts/run.sh && touch /skills/report/x", "ok"}}
	srv, err := New(Config{Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Origins: []string{bucket.URL}, Cache: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	missing := skills.Ref{Name: "missing", Digest: "sha256:" + strings.Repeat("a", 64), URL: bucket.URL + "/missing.tar.zst"}
	_, events := post(t, hs.URL, "", TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Skills: []skills.Ref{report, gone, missing}})
	var res TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)
	if res.Error != "" || len(res.Messages) < 2 {
		t.Fatalf("result %+v", res)
	}
	if len(res.SkillErrors) != 1 || !strings.Contains(res.SkillErrors["missing"], "404") {
		t.Fatalf("skill errors %v", res.SkillErrors)
	}
	if got := res.Messages[1].Content; got != "report\nreport-ok\ntouch: cannot touch '/skills/report/x': Read-only file system\n[exit code 1]" {
		t.Fatalf("output %q", got)
	}
	sys := m.reqs[0].System
	if !strings.HasSuffix(sys, "\n\n- report: Monthly reports. Use for reports.\n</skills>") || strings.Contains(sys, "- gone") || strings.Contains(sys, "missing") {
		t.Fatalf("system prompt:\n%s", sys)
	}

	elsewhere := report
	elsewhere.URL = "http://169.254.169.254/latest/meta-data"
	for _, refs := range [][]skills.Ref{{report, report}, {{Name: "report", Digest: "sha256:1", URL: report.URL}}, {elsewhere}} {
		resp, _ := post(t, hs.URL, "", TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Skills: refs})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("skills %v: status %d", refs, resp.StatusCode)
		}
	}
	none, _ := New(Config{Model: m, Store: &dirs{root: t.TempDir()}})
	hs2 := httptest.NewServer(none)
	defer hs2.Close()
	if resp, _ := post(t, hs2.URL, "", TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Skills: []skills.Ref{report}}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("no store: status %d", resp.StatusCode)
	}
}

// The skills past the catalog's budget are described in /skills/INDEX.md,
// which the sandbox can read.
func TestSkillIndex(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	bundles := t.TempDir()
	bucket := httptest.NewServer(http.FileServer(http.Dir(bundles)))
	defer bucket.Close()
	report := skillRef(t, bundles, bucket.URL, "report", "---\nname: report\ndescription: >\n  Monthly reports.\n  Use for reports.\n---\n", map[string]string{})
	m := &script{steps: []string{"$ cat /skills/INDEX.md && ls /skills", "ok"}}
	srv, err := New(Config{Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Origins: []string{bucket.URL}, Cache: t.TempDir()}, MaxCatalogBytes: 10})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	_, events := post(t, hs.URL, "", TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Skills: []skills.Ref{report}})
	var res TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)
	if len(res.Messages) < 2 || res.Messages[1].Content != "- report: Monthly reports. Use for reports.\nINDEX.md\nreport\n[exit code 0]" {
		t.Fatalf("result %+v", res)
	}
}

// Past the byte budget, skills are listed by name, in the turn's order,
// with their descriptions in INDEX.md, and no description is cut.
func TestSkillCatalogBudget(t *testing.T) {
	list := []skills.Skill{{Name: "a", Description: "A."}, {Name: "b", Description: "B is\n  long."}, {Name: "c", Description: "C."}}
	got := skillsSection(list, len("- a: A.")+5)
	if !strings.Contains(got, "\n- a: A.\n- described in /skills/INDEX.md: b, c\n</skills>") {
		t.Fatalf("section:\n%s", got)
	}
	if !strings.Contains(got, "follow the instructions. Not every skill is described here: the last line lists the others by name, and /skills/INDEX.md describes them. Before a task that no description here fits, even one you could do without a skill, read /skills/INDEX.md: one of them may fit it.\n") {
		t.Fatalf("section:\n%s", got)
	}
	if strings.Contains(skillsSection(list[:1], 8<<10), "INDEX") {
		t.Fatal("INDEX.md named with every skill described")
	}
	if got := indexFile(list, len("- a: A.")+5); got != "- b: B is long.\n- c: C.\n" {
		t.Fatalf("index %q", got)
	}
	if got := indexFile(list, 8<<10); got != "" {
		t.Fatalf("index with every skill described: %q", got)
	}
}

// Drain refuses new turns, and pauses a turn still running when its wait
// ends: the turn stops once its command finishes and says "paused".
func TestDrain(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ sleep 1", "never reached"}}
	srv, err := New(Config{Model: m, Store: &dirs{root: t.TempDir()}, Key: "k"})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	result := make(chan TurnResult)
	go func() {
		_, events := post(t, hs.URL, "k", TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}})
		var res TurnResult
		for _, e := range events {
			if e.name == "result" {
				json.Unmarshal([]byte(e.data), &res)
			}
		}
		result <- res
	}()
	for len(m.requestsSoFar()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	drained := make(chan struct{})
	go func() { srv.Drain(ctx); close(drained) }()
	time.Sleep(20 * time.Millisecond)
	if resp, _ := post(t, hs.URL, "k", TurnRequest{ConversationID: "d", Instructions: "x", History: []agent.Message{agent.User("go")}}); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("a turn during drain got %d, want 503", resp.StatusCode)
	}
	res := <-result
	if res.Stop != agent.StopPaused || len(m.requestsSoFar()) != 1 {
		t.Errorf("stop %q after %d model calls, want paused after 1", res.Stop, len(m.requestsSoFar()))
	}
	select {
	case <-drained:
	case <-time.After(5 * time.Second):
		t.Fatal("Drain did not return after the turn ended")
	}
}

func (m *script) requestsSoFar() []agent.Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.reqs)
}
