package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/client"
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

// shopnexus is the turn's tool source: one read tool, one whose result
// breaks its output schema, and one that returns nothing. Its handlers run
// in the test, as a caller's would.
func shopnexus(extra ...client.Tool) *client.Source {
	type listIn struct {
		Limit int `json:"limit,omitempty"`
	}
	type uri struct {
		URI string `json:"uri"`
	}
	type id struct {
		ID string `json:"id"`
	}
	return client.NewSource("shopnexus", append(extra,
		client.NewTool("closeTicket", "Close a ticket.", func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil }),
		client.Tool{
			Spec: source.Tool{Name: "getBroken", Summary: "Answer wrongly.", InputSchema: json.RawMessage(`{"type":"object"}`), OutputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`)},
			Run: func(context.Context, json.RawMessage) (client.Result, error) {
				return client.Result{JSON: json.RawMessage(`{"uri":"x"}`)}, nil
			},
		},
		client.NewTool("listOrders", "List orders.", func(_ context.Context, in listIn) (uri, error) {
			if in.Limit == 0 {
				return uri{URI: "/v1/orders"}, nil
			}
			return uri{URI: fmt.Sprint("/v1/orders?limit=", in.Limit)}, nil
		}),
		client.NewTool("cancelOrder", "Cancel an order.", func(_ context.Context, in id) (id, error) {
			return id{}, fmt.Errorf("order %s is in state shipped (Authorization: Bearer sk-live-123)", in.ID)
		}),
		client.NewTool("replyTicket", "Reply in a ticket.", func(_ context.Context, in id) (id, error) {
			return in, nil
		}, client.Approval()),
	)...)
}

// withTools returns cfg with agent-tool mounted.
func withTools(cfg Config) Config {
	cfg.ToolCommand = toolCommand
	cfg.Sandbox.ReadOnly = append(cfg.Sandbox.ReadOnly, filepath.Dir(toolCommand))
	return cfg
}

// start runs a turn through the client with the given sources, and
// returns its events and result.
func start(t *testing.T, base, key string, req api.TurnRequest, sources ...*client.Source) ([]agent.Event, api.TurnResult) {
	t.Helper()
	c := &client.Client{URL: base, Key: key}
	stream, err := c.Start(t.Context(), req, sources...)
	if err != nil {
		t.Fatal(err)
	}
	var events []agent.Event
	for e := range stream.Events() {
		events = append(events, e)
	}
	res, err := stream.Result()
	if err != nil {
		t.Fatal(err)
	}
	return events, res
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
	mirror, _ := net.Listen("tcp", "127.0.0.1:0")
	go http.Serve(mirror, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "registry "+r.URL.Path) }))
	t.Cleanup(func() { mirror.Close() })

	ws := &dirs{root: t.TempDir()}
	srv, err := New(withTools(Config{
		Model: m, Store: ws, Key: "k",
		PackageProxy: mirror.Addr().String(),
	}))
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
	events, res := start(t, hs.URL, "k", api.TurnRequest{
		ConversationID: "conv-1",
		Instructions:   "You are the console assistant.",
		History:        []agent.Message{{Role: agent.RoleUser, Context: "staff: Lan", Content: "go"}},
	}, shopnexus().Only("listOrders", "getBroken", "closeTicket"))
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
	if !strings.HasPrefix(sys, "You are the console assistant.\n\n<harness>") || !strings.Contains(sys, "\n\n<tools>\n") || !strings.Contains(sys, "\nshopnexus\n- closeTicket: Close a ticket.\n- getBroken → {id}: Answer wrongly.\n- listOrders limit? → {uri}: List orders.\n</tools>") || strings.Contains(sys, "[approval]") || !strings.Contains(sys, "from a package proxy") {
		t.Fatalf("system prompt:\n%s", sys)
	}
	if first := m.reqs[0].Messages[0].Content; first != "<context>\nstaff: Lan\n</context>\n\ngo" {
		t.Fatalf("first message %q", first)
	}
	types := make([]string, 0, len(events))
	for _, e := range events {
		types = append(types, e.Type)
	}
	if got := strings.Join(types, " "); !strings.HasPrefix(got, "tool_call tool_result step tool_call") || !strings.HasSuffix(got, "text step") {
		t.Fatalf("events %s", got)
	}
}

// modelFunc is a model that is a function.
type modelFunc func(ctx context.Context, req agent.Request, delta func(agent.Delta)) (agent.Response, error)

func (f modelFunc) Stream(ctx context.Context, req agent.Request, delta func(agent.Delta)) (agent.Response, error) {
	return f(ctx, req, delta)
}

// gated is a workspace store whose Open waits for gate, or fails.
type gated struct {
	dirs

	gate chan struct{}
	fail error
}

func (g *gated) Open(ctx context.Context, id string) (string, error) {
	select {
	case <-g.gate:
	case <-time.After(5 * time.Second):
		return "", errors.New("the gate never opened")
	}
	if g.fail != nil {
		return "", g.fail
	}
	return g.dirs.Open(ctx, id)
}

// The first model call runs while the workspace is restored: a store that
// lets Open finish only once the model has been called still gives a turn
// whose tools run. A workspace that fails ends the turn with its error,
// and is not saved.
func TestSandboxStartsAlongside(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	for _, fail := range []error{nil, errors.New("garage is down")} {
		store := &gated{gate: make(chan struct{}), fail: fail}
		store.root = t.TempDir()
		m := &script{steps: []string{"$ echo hi", "Done."}}
		var once sync.Once
		model := modelFunc(func(ctx context.Context, req agent.Request, delta func(agent.Delta)) (agent.Response, error) {
			once.Do(func() { close(store.gate) })
			return m.Stream(ctx, req, delta)
		})
		srv, err := New(Config{Model: model, Store: store})
		if err != nil {
			t.Fatal(err)
		}
		hs := httptest.NewServer(srv)
		_, events := post(t, hs.URL, "", api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}})
		hs.Close()
		var res api.TurnResult
		json.Unmarshal([]byte(events[len(events)-1].data), &res)
		if fail == nil {
			if res.Error != "" || res.Stop != agent.StopDone || len(res.Messages) != 3 || res.Messages[1].Content != "hi\n[exit code 0]" || len(store.saved) != 1 {
				t.Fatalf("result %+v, saved %v", res, store.saved)
			}
			continue
		}
		if res.Error != "workspace: garage is down" || len(store.saved) != 0 {
			t.Fatalf("failed workspace: result %+v, saved %v", res, store.saved)
		}
	}
}

// The caller runs each call: its handler learns which turn the call is
// from, its error reaches the model as is with secrets removed, and an
// approval tool's result is pending.
func TestCallerRunsCalls(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ shopnexus whoami; shopnexus cancelOrder id=SN-1; shopnexus replyTicket id=T-1", "ok"}}
	srv, err := New(withTools(Config{Model: m, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	var got client.Call
	whoami := client.NewTool("whoami", "Who the call is from.", func(ctx context.Context, _ struct{}) (struct{}, error) {
		got = client.CallOf(ctx)
		return struct{}{}, nil
	})
	_, res := start(t, hs.URL, "", api.TurnRequest{ConversationID: "c", TurnID: "t", Instructions: "x", History: []agent.Message{agent.User("go")}},
		shopnexus(whoami).Only("whoami", "cancelOrder", "replyTicket"))
	if got != (client.Call{ConversationID: "c", TurnID: "t", ID: "call-1", Source: "shopnexus", Tool: "whoami"}) {
		t.Fatalf("call %+v", got)
	}
	want := "ok\norder SN-1 is in state shipped (Authorization: Bearer REDACTED)\n" + `{"id":"T-1"}` + "\naccepted, not finished yet\n[exit code 0]"
	if len(res.Messages) < 3 || res.Messages[1].Content != want {
		t.Fatalf("messages %+v", res.Messages)
	}
}

// A call the caller does not answer in time fails, and the model reads
// that it may still have run.
func TestCallTimeout(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ shopnexus slow", "ok"}}
	srv, err := New(withTools(Config{Model: m, Store: &dirs{root: t.TempDir()}, CallTimeout: 200 * time.Millisecond}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	slow := client.NewTool("slow", "Take long.", func(ctx context.Context, _ struct{}) (struct{}, error) {
		<-ctx.Done()
		return struct{}{}, ctx.Err()
	})
	_, res := start(t, hs.URL, "", api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}, client.NewSource("shopnexus", slow))
	want := "shopnexus slow got no result within 200ms; it may still have run, so check before you call it again\n[exit code 1]"
	if len(res.Messages) < 3 || res.Messages[1].Content != want {
		t.Fatalf("messages %+v", res.Messages)
	}
}

// A turn whose sources are wrong is refused: a source named like a
// command the sandbox has or not a plain name, two of the same name, or a
// tool with a bad name or a schema that does not compile.
func TestSourceProblems(t *testing.T) {
	tool := func(name, schema string) source.Tool {
		return source.Tool{Name: name, InputSchema: json.RawMessage(schema)}
	}
	ok := tool("listOrders", `{"type":"object"}`)
	for name, list := range map[string][]api.Source{
		"system command": {{Name: "bash", Tools: []source.Tool{ok}}},
		"capital":        {{Name: "Shop", Tools: []source.Tool{ok}}},
		"slash":          {{Name: "a/b", Tools: []source.Tool{ok}}},
		"agent-tool":     {{Name: "agent-tool", Tools: []source.Tool{ok}}},
		"empty name":     {{Name: "", Tools: []source.Tool{ok}}},
		"no tools":       {{Name: "shop"}},
		"two sources":    {{Name: "shop", Tools: []source.Tool{ok}}, {Name: "shop", Tools: []source.Tool{ok}}},
		"two tools":      {{Name: "shop", Tools: []source.Tool{ok, ok}}},
		"help":           {{Name: "shop", Tools: []source.Tool{tool("help", `{}`)}}},
		"tool name":      {{Name: "shop", Tools: []source.Tool{tool("a b", `{}`)}}},
		"bad schema":     {{Name: "shop", Tools: []source.Tool{tool("x", `{"type":"nope"}`)}}},
	} {
		if _, problem := openSources(list); problem == "" {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, problem := openSources([]api.Source{{Name: "shop", Tools: []source.Tool{ok}}}); problem != "" {
		t.Fatal(problem)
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
	good := api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}
	for name, c := range map[string]struct {
		key  string
		req  api.TurnRequest
		code int
	}{
		"bad key":         {"nope", good, 401},
		"no instructions": {"k", api.TurnRequest{ConversationID: "c", History: good.History}, 400},
		"no history":      {"k", api.TurnRequest{ConversationID: "c", Instructions: "x"}, 400},
		"ends with assistant": {"k", api.TurnRequest{
			ConversationID: "c", Instructions: "x",
			History: []agent.Message{agent.User("q"), {Role: agent.RoleAssistant, Content: "a"}},
		}, 400},
		"no conversation":  {"k", api.TurnRequest{Instructions: "x", History: good.History}, 400},
		"bad conversation": {"k", api.TurnRequest{ConversationID: "a/b", Instructions: "x", History: good.History}, 400},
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
	data, _ := json.Marshal(api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}})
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
	_, events := post(t, hs.URL, "k", api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Deadline: time.Now().Add(time.Second)})
	var res api.TurnResult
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
	turn := api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}
	if resp, _ := post(t, hs.URL, "", turn); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("no model, no default: %d", resp.StatusCode)
	}
	turn.Model, turn.ModelKey = "console-agent", "sk-bf-staff"
	if _, ev := post(t, hs.URL, "", turn); ev[len(ev)-1].name != "result" || strings.Join(got, ",") != "console-agent/sk-bf-staff" {
		t.Fatalf("events %v, models %v", ev, got)
	}
}

// control sends a control to the turn in conversation "c".
func control(t *testing.T, base, action string, body api.ControlRequest) int {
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
	turn := func(t *testing.T, hs *httptest.Server, steps func(), conv string) api.TurnResult {
		t.Helper()
		done := make(chan []event)
		go func() {
			_, events := post(t, hs.URL, "k", api.TurnRequest{ConversationID: conv, TurnID: "t1", Instructions: "x", History: []agent.Message{agent.User("go")}})
			done <- events
		}()
		time.Sleep(500 * time.Millisecond) // let the first command start running
		steps()
		events := <-done
		var res api.TurnResult
		json.Unmarshal([]byte(events[len(events)-1].data), &res)
		return res
	}

	t.Run("pause", func(t *testing.T) {
		m := &script{steps: []string{"$ sleep 1.5; echo slept", "$ echo two", "never"}}
		hs, _ := setup(t, m)
		res := turn(t, hs, func() {
			if code := control(t, hs.URL, "pause", api.ControlRequest{TurnID: "other"}); code != http.StatusNotFound {
				t.Errorf("pause of another turn: %d", code)
			}
			if code := control(t, hs.URL, "steer", api.ControlRequest{TurnID: "t1", Content: "only shipped"}); code != http.StatusNoContent {
				t.Errorf("steer: %d", code)
			}
			if code := control(t, hs.URL, "pause", api.ControlRequest{TurnID: "t1"}); code != http.StatusNoContent {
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
			if code := control(t, hs.URL, "stop", api.ControlRequest{TurnID: "t1"}); code != http.StatusNoContent {
				t.Errorf("stop: %d", code)
			}
		}, "c")
		if res.Stop != agent.StopStopped || len(res.Messages) != 2 || res.Messages[1].Content != "[killed: the user stopped the turn]" ||
			time.Since(start) > 10*time.Second {
			t.Fatalf("result %+v after %s", res, time.Since(start))
		}
		if code := control(t, hs.URL, "stop", api.ControlRequest{TurnID: "t1"}); code != http.StatusNotFound {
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

// skillBundle creates a skill with this SKILL.md and files, and returns
// it, under name, with its bundle.
func skillBundle(t *testing.T, name, skillMD string, files map[string]string) (ref api.Skill, bundle []byte) {
	t.Helper()
	dir := t.TempDir()
	files["SKILL.md"] = skillMD
	for p, content := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), []byte(content), 0o755)
	}
	var buf bytes.Buffer
	digest, err := skills.Bundle(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	return api.Skill{Name: name, Digest: digest}, buf.Bytes()
}

// putSkill uploads a bundle and returns the status.
func putSkill(t *testing.T, base, digest string, bundle []byte) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPut, base+"/v1/skills/"+digest, bytes.NewReader(bundle))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// A turn's skills are mounted read-only at /skills and listed in the
// system prompt. One the runtime lacks gets a 424 that names it. A skill
// that needs a missing command is left out, and so is one whose SKILL.md
// names another skill, which the result reports.
func TestSkills(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	report, reportBundle := skillBundle(t, "report", "---\nname: report\ndescription: >\n  Monthly reports.\n  Use for reports.\n---\nRun scripts/run.sh.\n", map[string]string{"scripts/run.sh": "#!/bin/sh\necho report-ok\n"})
	gone, goneBundle := skillBundle(t, "gone", "---\nname: gone\ndescription: Needs a command.\nmetadata:\n  den-requires: no-such-command\n---\n", map[string]string{})
	m := &script{steps: []string{"$ ls /skills && /skills/report/scripts/run.sh && touch /skills/report/x", "ok"}}
	srv, err := New(Config{Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Cache: t.TempDir(), MaxSize: 64 << 10}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	turn := func(refs ...api.Skill) api.TurnRequest {
		return api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Skills: refs}
	}
	renamed := api.Skill{Name: "renamed", Digest: report.Digest}

	data, _ := json.Marshal(turn(report, gone))
	resp, err := http.Post(hs.URL+"/v1/turns", "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var refusal api.Error
	json.NewDecoder(resp.Body).Decode(&refusal)
	resp.Body.Close()
	if resp.StatusCode != http.StatusFailedDependency || strings.Join(refusal.MissingSkills, ",") != report.Digest+","+gone.Digest {
		t.Fatalf("missing: %d %+v", resp.StatusCode, refusal)
	}
	for digest, want := range map[string]int{
		report.Digest:                       http.StatusNoContent,
		gone.Digest:                         http.StatusNoContent,
		"sha256:" + strings.Repeat("a", 64): http.StatusBadRequest, // another hash
		"md5:x":                             http.StatusBadRequest,
	} {
		bundle := reportBundle
		if digest == gone.Digest {
			bundle = goneBundle
		}
		if got := putSkill(t, hs.URL, digest, bundle); got != want {
			t.Errorf("put %s: %d, want %d", digest, got, want)
		}
	}
	if got := putSkill(t, hs.URL, "sha256:"+strings.Repeat("b", 64), make([]byte, 65<<10)); got != http.StatusRequestEntityTooLarge {
		t.Errorf("too large: %d", got)
	}

	_, events := post(t, hs.URL, "", turn(report, gone, renamed))
	var res api.TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)
	if res.Error != "" || len(res.Messages) < 2 {
		t.Fatalf("result %+v", res)
	}
	if len(res.SkillErrors) != 1 || !strings.Contains(res.SkillErrors["renamed"], `names it "report"`) {
		t.Fatalf("skill errors %v", res.SkillErrors)
	}
	if got := res.Messages[1].Content; got != "report\nreport-ok\ntouch: cannot touch '/skills/report/x': Read-only file system\n[exit code 1]" {
		t.Fatalf("output %q", got)
	}
	sys := m.reqs[0].System
	if !strings.HasSuffix(sys, "\n\n- report: Monthly reports. Use for reports.\n</skills>") || strings.Contains(sys, "- gone") || strings.Contains(sys, "renamed") {
		t.Fatalf("system prompt:\n%s", sys)
	}

	for _, refs := range [][]api.Skill{{report, report}, {{Name: "report", Digest: "sha256:1"}}} {
		resp, _ := post(t, hs.URL, "", turn(refs...))
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("skills %v: status %d", refs, resp.StatusCode)
		}
	}
	none, _ := New(Config{Model: m, Store: &dirs{root: t.TempDir()}})
	hs2 := httptest.NewServer(none)
	defer hs2.Close()
	if resp, _ := post(t, hs2.URL, "", turn(report)); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("no store: status %d", resp.StatusCode)
	}
	if got := putSkill(t, hs2.URL, report.Digest, reportBundle); got != http.StatusNotFound {
		t.Errorf("no store: put %d", got)
	}
}

// A skill the runtime lacks is fetched from its URL, with no 424. One
// whose fetch fails gets the 424 with why, and the client falls back to
// uploading it. A URL at an origin the runtime does not fetch from is
// refused.
func TestSkillURLs(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	report, reportBundle := skillBundle(t, "report", "---\nname: report\ndescription: Monthly reports.\n---\n", map[string]string{})
	csv, csvBundle := skillBundle(t, "csv", "---\nname: csv\ndescription: CSV files.\n---\n", map[string]string{})
	var fetches sync.Map
	bucket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := fetches.LoadOrStore(r.URL.Path, new(int))
		*n.(*int)++
		if r.URL.Path == "/report" {
			w.Write(reportBundle)
			return
		}
		w.WriteHeader(http.StatusForbidden) // an expired signature
	}))
	defer bucket.Close()
	m := &script{steps: []string{"ok", "ok"}}
	srv, err := New(Config{Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Cache: t.TempDir(), Origins: []string{bucket.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	turn := func(refs ...api.Skill) api.TurnRequest {
		return api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Skills: refs}
	}
	report.URL = bucket.URL + "/report?X-Amz-Signature=secret"
	csv.URL = bucket.URL + "/csv?X-Amz-Signature=secret"

	if resp, _ := post(t, hs.URL, "", turn(api.Skill{Name: "report", Digest: report.Digest, URL: "https://elsewhere.example.com/report"})); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("other origin: %d", resp.StatusCode)
	}

	data, _ := json.Marshal(turn(report, csv))
	resp, err := http.Post(hs.URL+"/v1/turns", "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var refusal api.Error
	json.NewDecoder(resp.Body).Decode(&refusal)
	resp.Body.Close()
	if resp.StatusCode != http.StatusFailedDependency || strings.Join(refusal.MissingSkills, ",") != csv.Digest ||
		!strings.Contains(refusal.Error, "skill csv: fetch "+bucket.URL+"/csv: 403 Forbidden") || strings.Contains(refusal.Error, "secret") {
		t.Fatalf("csv not fetched: %d %+v", resp.StatusCode, refusal)
	}

	c := &client.Client{URL: hs.URL, Bundle: func(context.Context, api.Skill) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(csvBundle)), nil
	}}
	stream, err := c.Start(t.Context(), turn(report, csv))
	if err != nil {
		t.Fatal(err)
	}
	for range stream.Events() {
	}
	if res, err := stream.Result(); err != nil || res.Error != "" {
		t.Fatalf("result %+v %v", res, err)
	}
	if sys := m.reqs[0].System; !strings.Contains(sys, "- report: Monthly reports.\n- csv: CSV files.\n") {
		t.Fatalf("system prompt:\n%s", sys)
	}
	// The bundle the runtime has is not fetched again.
	if n, _ := fetches.Load("/report"); *n.(*int) != 1 {
		t.Errorf("report fetched %d times", *n.(*int))
	}
}

// The catalog shows a skill's metadata.when, or its description. A
// turn whose catalog does not fit in the budget is refused before the
// stream starts.
func TestSkillCatalogBudget(t *testing.T) {
	list := []skills.Skill{
		{Name: "a", Description: "Does a.", Metadata: map[string]string{"when": "Use when\n  asked for a."}},
		{Name: "b", Description: "B is\n  long."},
	}
	got := skillsSection(list)
	if !strings.HasSuffix(got, "follow the instructions.\n\n- a: Use when asked for a.\n- b: B is long.\n</skills>") {
		t.Fatalf("section:\n%s", got)
	}
	_, size := catalog(list)
	if size != len("- a: Use when asked for a.\n- b: B is long.\n") || overBudget(list, size) != "" {
		t.Fatalf("size %d", size)
	}
	if p := overBudget(list, size-1); !strings.Contains(p, "over this runtime's") {
		t.Fatalf("over budget: %q", p)
	}
}

// A turn whose skills' catalog is over the budget gets a 400, with no
// stream.
func TestSkillsOverBudget(t *testing.T) {
	report, bundle := skillBundle(t, "report", "---\nname: report\ndescription: Monthly reports, for whenever someone asks for one.\n---\n", map[string]string{})
	store := &skills.Store{Cache: t.TempDir()}
	if err := store.Put(report.Digest, bytes.NewReader(bundle)); err != nil {
		t.Fatal(err)
	}
	srv, err := New(Config{Model: &script{}, Store: &dirs{root: t.TempDir()}, Skills: store, MaxCatalogBytes: 20})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	resp, events := post(t, hs.URL, "", api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Skills: []api.Skill{report}})
	if resp.StatusCode != http.StatusBadRequest || len(events) != 0 {
		t.Fatalf("status %d, %d events", resp.StatusCode, len(events))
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
	result := make(chan api.TurnResult)
	go func() {
		_, events := post(t, hs.URL, "k", api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}})
		var res api.TurnResult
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
	if resp, _ := post(t, hs.URL, "k", api.TurnRequest{ConversationID: "d", Instructions: "x", History: []agent.Message{agent.User("go")}}); resp.StatusCode != http.StatusServiceUnavailable {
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
