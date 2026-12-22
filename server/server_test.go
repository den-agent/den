package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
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

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/skills"
	"github.com/den-agent/den/source"
	"github.com/den-agent/den/telemetry/telemetrytest"
	"github.com/den-agent/den/workspace"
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
		client.Tool{ // accepted, not finished: a reply that goes out with the next batch
			Spec: source.Tool{Name: "replyTicket", Summary: "Reply in a ticket.", InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`)},
			Run: func(_ context.Context, input json.RawMessage) (client.Result, error) {
				return client.Result{JSON: input, Pending: true}, nil
			},
		},
		client.NewTool("refundOrder", "Refund an order, once a person approves.", func(context.Context, id) (struct{}, error) {
			return struct{}{}, client.Declined("the customer already got a voucher")
		}),
	)...)
}

// testInline is the output the tests' model sees whole: a sandbox has no
// default for it.
const testInline = 16 << 10

// withTools returns cfg with agent-tool mounted.
func withTools(cfg Config) Config {
	cfg.ToolCommand = toolCommand
	cfg.Sandbox.ReadOnly = append(cfg.Sandbox.ReadOnly, filepath.Dir(toolCommand))
	return cfg
}

// start runs a turn through the client with the given sources, and
// returns its events and result.
func start(t *testing.T, base string, req api.TurnRequest, sources ...*client.Source) ([]agent.Event, api.TurnResult) {
	t.Helper()
	c := &client.Client{URL: base + "/invocations"}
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
	if input, ok := strings.CutPrefix(step, "bash "); ok { // bash's whole input, as JSON
		return agent.Response{Message: agent.Message{ToolCalls: []agent.ToolCall{{ID: fmt.Sprint("call_", n), Name: "bash", Input: input}}}}, nil
	}
	if name, ok := strings.CutPrefix(step, "skill "); ok {
		input, _ := json.Marshal(map[string]string{"name": name})
		return agent.Response{Message: agent.Message{ToolCalls: []agent.ToolCall{{ID: fmt.Sprint("call_", n), Name: agent.SkillTool, Input: string(input)}}}}, nil
	}
	if path, ok := strings.CutPrefix(step, "view "); ok {
		input, _ := json.Marshal(map[string]string{"path": path})
		return agent.Response{Message: agent.Message{ToolCalls: []agent.ToolCall{{ID: fmt.Sprint("call_", n), Name: "view", Input: string(input)}}}}, nil
	}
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

func (d *dirs) Open(_ context.Context, id string, from *workspace.Version) (dir, restored string, err error) {
	dir = filepath.Join(d.root, id)
	restored = api.WorkspaceLocal
	if from == nil {
		restored = api.WorkspaceNew
	}
	return dir, restored, os.MkdirAll(dir, 0o755)
}

func (*dirs) Release(context.Context, string) error { return nil }

func (d *dirs) Save(_ context.Context, id string, to workspace.Version) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.saved = append(d.saved, id+"@"+to.Name)
	return 1, nil
}

type event struct {
	name string
	data string
}

// invoke posts a JSON body to /invocations and returns the answer: its
// status, and the refusal it holds, if any.
func invoke(t *testing.T, base string, body []byte) (status int, refusal api.Error) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, base+"/invocations", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	json.Unmarshal(data, &refusal)
	return resp.StatusCode, refusal
}

// post sends a turn and returns the code of its refusal, or "" and the
// events of its stream.
func post(t *testing.T, base string, turn api.TurnRequest) (code string, events []event) {
	t.Helper()
	data, _ := json.Marshal(api.Invocation{Turn: &turn})
	req, _ := http.NewRequest(http.MethodPost, base+"/invocations", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		var refusal api.Error
		json.NewDecoder(resp.Body).Decode(&refusal)
		return refusal.Code, nil
	}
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
	return "", events
}

// wsOrigin is where the test turns' workspace versions are; the dirs
// store does not fetch them.
const wsOrigin = "http://workspaces.test"

// savedAs is a turn's workspace that starts from version from ("" for
// none) and is saved as version to.
func savedAs(from, to string) *api.Workspace {
	ws := &api.Workspace{To: &api.WorkspaceVersion{Version: to, URL: wsOrigin + "/c/" + to}}
	if from != "" {
		ws.From = &api.WorkspaceVersion{Version: from, URL: wsOrigin + "/c/" + from}
	}
	return ws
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
		Sandbox: sandbox.Config{MaxInline: testInline},
		Model:   m, Store: ws, WorkspaceOrigins: []string{wsOrigin},
		PackageProxy: mirror.Addr().String(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	t.Cleanup(hs.Close)
	return hs, ws
}

// F-TURN-01.
// F-RUN-04.
// F-CALL-02 A2, E12.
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
	events, res := start(t, hs.URL, api.TurnRequest{
		ConversationID: "conv-1",
		Instructions:   "You are the console assistant.",
		History:        []agent.Message{{Role: agent.RoleUser, Context: "staff: Lan", Content: "go"}},
		Workspace:      savedAs("", "t1"),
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
		"shopnexus closeTicket: ok, no result\n[exit code 0]",
		"registry /npm/left-pad\n[exit code 0]",
		"0\n[exit code 0]",
	}
	if strings.Join(outputs, "|") != strings.Join(want, "|") {
		t.Fatalf("outputs\n%q\nwant\n%q", outputs, want)
	}
	if data, _ := os.ReadFile(filepath.Join(ws.root, "conv-1", "note.txt")); string(data) != "hello\n" {
		t.Fatalf("workspace file %q", data)
	}
	if len(ws.saved) != 1 || ws.saved[0] != "conv-1@t1" {
		t.Fatalf("saved %v", ws.saved)
	}
	if w := res.Workspace; w == nil || *w != (api.WorkspaceResult{Restored: api.WorkspaceNew, Version: "t1", Bytes: 1}) {
		t.Fatalf("result's workspace %+v", w)
	}
	sys := m.reqs[0].System
	if !strings.HasPrefix(sys, "You are the console assistant.\n\n<harness>") || !strings.Contains(sys, "\n\n<tools>\n") || !strings.Contains(sys, "\nshopnexus\n- closeTicket: Close a ticket.\n- getBroken → {id: string}: Answer wrongly.\n- listOrders {limit?: number} → {uri: string}: List orders.\n</tools>") || strings.Contains(sys, "[approval]") || !strings.Contains(sys, "from a package proxy") {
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

func (g *gated) Open(ctx context.Context, id string, from *workspace.Version) (dir, restored string, err error) {
	select {
	case <-g.gate:
	case <-time.After(5 * time.Second):
		return "", "", errors.New("the gate never opened")
	}
	if g.fail != nil {
		return "", "", g.fail
	}
	return g.dirs.Open(ctx, id, from)
}

// The first model call runs while the workspace is restored: a store that
// lets Open finish only once the model has been called still gives a turn
// whose tools run. A workspace that fails ends the turn with its error,
// and is not saved.
// F-TURN-01 7, E10.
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
		srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: model, Store: store, WorkspaceOrigins: []string{wsOrigin}})
		if err != nil {
			t.Fatal(err)
		}
		hs := httptest.NewServer(srv)
		_, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Workspace: savedAs("", "t1")})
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
// from, its error reaches the model as is with secrets removed, a pending
// result says so, and a declined call says that it did not run and must
// not be worked around.
// F-CALL-02 A2, A3, E9, E10. F-CLIENT-03.
func TestCallerRunsCalls(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ shopnexus whoami; shopnexus cancelOrder id=SN-1; shopnexus replyTicket id=T-1; shopnexus refundOrder id=SN-2", "ok"}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}}))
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
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", TurnID: "t", Instructions: "x", History: []agent.Message{agent.User("go")}},
		shopnexus(whoami).Only("whoami", "cancelOrder", "replyTicket", "refundOrder"))
	if got != (client.Call{ConversationID: "c", TurnID: "t", ID: "call-1", Source: "shopnexus", Tool: "whoami", ToolCallID: "call_0"}) {
		t.Fatalf("call %+v", got)
	}
	want := "shopnexus whoami: ok, no result\norder SN-1 is in state shipped (Authorization: Bearer REDACTED)\n" + `{"id":"T-1"}` + "\nshopnexus replyTicket: accepted, not finished yet\n" +
		`shopnexus refundOrder was declined: a person reviewed it and said no, so it did not run. Their reason: "the customer already got a voucher". ` +
		"Do not run it again or do the same another way; tell the user it was declined.\n[exit code 1]"
	if len(res.Messages) < 3 || res.Messages[1].Content != want {
		t.Fatalf("messages %+v", res.Messages)
	}
}

// A call waits for the caller as long as it takes, such as a person who
// approves it: the command that made it outlasts its timeout and goes on
// as a job, whose end brings the call's result.
// F-CALL-02 6. R-CALL-02.
func TestCallWaits(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{`bash {"command":"shopnexus slow","timeout":1}`, "It waits for approval.", "Approved and done."}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	slow := client.NewTool("slow", "Wait for a person.", func(ctx context.Context, _ struct{}) (struct{}, error) {
		select {
		case <-time.After(2 * time.Second):
			return struct{}{}, nil
		case <-ctx.Done():
			return struct{}{}, ctx.Err()
		}
	})
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}, client.NewSource("shopnexus", slow))
	if res.Stop != agent.StopDone || len(res.Messages) != 5 || res.Messages[3].Content != "[background job 1 ended: shopnexus slow]\nshopnexus slow: ok, no result\n[exit code 0]" {
		t.Fatalf("result %+v", res)
	}
}

// A turn whose sources are wrong is refused: a source named like a
// command the sandbox has or not a plain name, two of the same name, or a
// tool with a bad name or a schema that does not compile.
// F-CALL-01 E1, E2, E3, E4, E5, E6, E7.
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
		if _, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: &script{}, Store: &dirs{}, Tools: tools}); err == nil {
			t.Errorf("tools %q accepted", tools)
		}
	}
	for tools, want := range map[string]string{
		"bash":                 "through one tool: bash.",
		"bash edit":            "through 2 tools: bash and edit.",
		"bash write edit":      "through 3 tools: bash, write and edit.",
		"bash write edit view": "through 4 tools: bash, write, edit and view.",
	} {
		if got := harnessSection(&Config{Tools: strings.Fields(tools)}, true, true, nil, false); !strings.Contains(got, want) {
			t.Errorf("%s: harness does not say %q", tools, want)
		}
	}
}

// F-TURN-01 E1, E2, E3, E4, E7.
// F-CTL-01 E1, E4.
// F-RUN-03 1, 2, A1.
// F-CALL-03 E1.
func TestRequests(t *testing.T) {
	m := &script{steps: []string{"ok"}, wait: make(chan struct{})}
	hs, _ := setup(t, m)
	good := api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}
	for name, c := range map[string]struct {
		req  api.TurnRequest
		code string
	}{
		"no instructions": {api.TurnRequest{ConversationID: "c", History: good.History}, api.CodeBadRequest},
		"no history":      {api.TurnRequest{ConversationID: "c", Instructions: "x"}, api.CodeBadRequest},
		"ends with assistant": {api.TurnRequest{
			ConversationID: "c", Instructions: "x",
			History: []agent.Message{agent.User("q"), {Role: agent.RoleAssistant, Content: "a"}},
		}, api.CodeBadRequest},
		"no conversation":  {api.TurnRequest{Instructions: "x", History: good.History}, api.CodeBadRequest},
		"bad conversation": {api.TurnRequest{ConversationID: "a/b", Instructions: "x", History: good.History}, api.CodeBadRequest},
		"unknown effort":   {api.TurnRequest{ConversationID: "c", Instructions: "x", History: good.History, Effort: "huge"}, api.CodeBadRequest},
		"hot temperature":  {api.TurnRequest{ConversationID: "c", Instructions: "x", History: good.History, Temperature: new(2.5)}, api.CodeBadRequest},
		"cold temperature": {api.TurnRequest{ConversationID: "c", Instructions: "x", History: good.History, Temperature: new(-0.1)}, api.CodeBadRequest},
		"negative limit":   {api.TurnRequest{ConversationID: "c", Instructions: "x", History: good.History, MaxOutputTokens: -1}, api.CodeBadRequest},
		"bad version": {api.TurnRequest{
			ConversationID: "c", Instructions: "x", History: good.History,
			Workspace: &api.Workspace{To: &api.WorkspaceVersion{Version: "a/b", URL: wsOrigin + "/c/x"}},
		}, api.CodeBadRequest},
		"workspace elsewhere": {api.TurnRequest{
			ConversationID: "c", Instructions: "x", History: good.History,
			Workspace: &api.Workspace{From: &api.WorkspaceVersion{Version: "t1", URL: "http://169.254.169.254/x"}},
		}, api.CodeBadRequest},
		"subagents, none here": {api.TurnRequest{
			ConversationID: "c", Instructions: "x", History: good.History,
			Subagents: &api.Subagents{},
		}, api.CodeBadRequest},
	} {
		if code, _ := post(t, hs.URL, c.req); code != c.code {
			t.Errorf("%s: code %q", name, code)
		}
	}
	// A refusal is a 200; an invocation names one
	// thing; a control names an action.
	for body, want := range map[string]struct {
		status int
		code   string
	}{
		`{}`:                       {200, api.CodeBadRequest},
		`{"turn":{},"control":{}}`: {200, api.CodeBadRequest},
		`{"control":{"conversation_id":"c","turn_id":"x","action":"nope"}}`:   {200, api.CodeBadRequest},
		`{"control":{"conversation_id":"c","turn_id":"x","action":"stop"}}`:   {200, api.CodeNoTurn},
		`{"call_result":{"conversation_id":"c","turn_id":"x","call_id":"y"}}`: {200, api.CodeNoTurn},
		`not json`: {200, api.CodeBadRequest},
	} {
		if status, refusal := invoke(t, hs.URL, []byte(body)); status != want.status || refusal.Code != want.code {
			t.Errorf("%s: %d %+v", body, status, refusal)
		}
	}
	// The body's conversation counts: a session header that names another
	// is refused, and one that names the same is not.
	for session, code := range map[string]string{"other": api.CodeBadRequest, "c": api.CodeNoTurn} {
		req, _ := http.NewRequest(http.MethodPost, hs.URL+"/invocations", strings.NewReader(`{"control":{"conversation_id":"c","turn_id":"x","action":"stop"}}`))
		req.Header.Set(api.SessionHeader, session)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var refusal api.Error
		json.NewDecoder(resp.Body).Decode(&refusal)
		resp.Body.Close()
		if refusal.Code != code {
			t.Errorf("session %s: %+v", session, refusal)
		}
	}
	for path, want := range map[string]string{"/healthz": "ok", "/ping": `{"status":"Healthy"}` + "\n"} {
		resp, err := http.Get(hs.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(body) != want {
			t.Errorf("GET %s: %d %q", path, resp.StatusCode, body)
		}
	}

	// A second turn in the same conversation while one is running is
	// refused, and the runtime is busy meanwhile.
	done := make(chan []event)
	go func() { _, ev := post(t, hs.URL, good); done <- ev }()
	time.Sleep(300 * time.Millisecond)
	if code, _ := post(t, hs.URL, good); code != api.CodeBusy {
		t.Errorf("concurrent turn: %q", code)
	}
	if resp, err := http.Get(hs.URL + "/ping"); err == nil {
		var ping api.Ping
		json.NewDecoder(resp.Body).Decode(&ping)
		resp.Body.Close()
		if ping.Status != "HealthyBusy" {
			t.Errorf("ping during a turn: %+v", ping)
		}
	}
	close(m.wait)
	if ev := <-done; ev[len(ev)-1].name != "result" {
		t.Errorf("first turn: %+v", ev)
	}
}

// A quiet stream gets a comment line every keepalive, and the events are
// still whole.
// F-TURN-01 5.
func TestKeepalive(t *testing.T) {
	defer func(d time.Duration) { keepalive = d }(keepalive)
	keepalive = 50 * time.Millisecond
	m := &script{steps: []string{"$ sleep 0.3", "done"}}
	hs, _ := setup(t, m)
	data, _ := json.Marshal(api.Invocation{Turn: &api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}})
	req, _ := http.NewRequest(http.MethodPost, hs.URL+"/invocations", strings.NewReader(string(data)))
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

// F-BOX-02 E3.
func TestDeadline(t *testing.T) {
	m := &script{steps: []string{"$ sleep 30", "never"}}
	hs, ws := setup(t, m)
	start := time.Now()
	_, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Deadline: time.Now().Add(time.Second), Workspace: savedAs("", "t1")})
	var res api.TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)
	if res.Stop != agent.StopDeadline || len(res.Messages) != 2 || res.Messages[1].Content != "[killed: the turn ended]" || time.Since(start) > 10*time.Second {
		t.Fatalf("result %+v after %s", res, time.Since(start))
	}
	if len(ws.saved) != 1 {
		t.Fatal("workspace not saved after the deadline")
	}
}

// F-TURN-01 A5.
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
	srv, _ := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, NewModel: newModel, Store: &dirs{root: t.TempDir()}})
	hs := httptest.NewServer(srv)
	defer hs.Close()
	turn := api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}
	if code, _ := post(t, hs.URL, turn); code != api.CodeBadRequest {
		t.Fatalf("no model, no default: %q", code)
	}
	turn.Model, turn.ModelKey = "console-agent", "sk-bf-staff"
	if _, ev := post(t, hs.URL, turn); ev[len(ev)-1].name != "result" || strings.Join(got, ",") != "console-agent/sk-bf-staff" {
		t.Fatalf("events %v, models %v", ev, got)
	}
}

// A command that outlasts its timeout goes on as a job. Once the model
// has answered, the turn waits for it, and its end wakes the model with a
// notice. A pause while it waits ends the turn with a notice that the job
// was killed, so the turn that resumes it knows.
// F-CTL-02 A2, A3, A4.
// F-BOX-02 A1. F-BOX-03 5, 6, A1, A3.
func TestJobs(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	moved := `bash {"command":"sleep 1.5; echo built","timeout":1}`
	t.Run("waited", func(t *testing.T) {
		rec := telemetrytest.Record(t)
		m := &script{steps: []string{moved, "The build is running.", "It is built."}}
		hs, _ := setup(t, m)
		_, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("build")}})
		var res api.TurnResult
		json.Unmarshal([]byte(events[len(events)-1].data), &res)
		if res.Stop != agent.StopDone || len(res.Messages) != 5 || !strings.HasPrefix(res.Messages[1].Content, "[still running after 1s") ||
			!res.Messages[3].Notice || res.Messages[3].Content != "[background job 1 ended: sleep 1.5; echo built]\nbuilt\n[exit code 0]" ||
			res.Messages[4].Content != "It is built." {
			t.Fatalf("result %+v", res)
		}
		// The job's span lasts until it ends, under the call that started it.
		job := telemetrytest.Find(t, rec, "bash job")
		telemetrytest.ChildOf(t, job, telemetrytest.Find(t, rec, "execute_tool bash").SpanContext())
		if job.EndTime().Sub(job.StartTime()) < 400*time.Millisecond {
			t.Errorf("the job's span lasted %s", job.EndTime().Sub(job.StartTime()))
		}
	})
	// A steer while it runs comes with a notice of how far each job has
	// got: the end of its output so far.
	t.Run("steered", func(t *testing.T) {
		rec := telemetrytest.Record(t)
		m := &script{steps: []string{`bash {"command":"echo started; sleep 2; echo built","timeout":1}`, "The build is running.", "It has started.", "It is built."}}
		hs, _ := setup(t, m)
		done := make(chan []event)
		go func() {
			_, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", TurnID: "t1", Instructions: "x", History: []agent.Message{agent.User("build")}})
			done <- events
		}()
		time.Sleep(1300 * time.Millisecond) // the command has moved, and the model answered
		if code := control(t, hs.URL, "steer", api.ControlRequest{TurnID: "t1", Content: "How far along is it?"}); code != "" {
			t.Fatalf("steer: %q", code)
		}
		events := <-done
		var res api.TurnResult
		json.Unmarshal([]byte(events[len(events)-1].data), &res)
		if res.Stop != agent.StopDone || len(res.Messages) != 8 || res.Messages[3].Content != "How far along is it?" ||
			!res.Messages[4].Notice || res.Messages[4].Content != "[background job 1 is still running: echo started; sleep 2; echo built]\nstarted" ||
			res.Messages[5].Content != "It has started." || !strings.HasPrefix(res.Messages[6].Content, "[background job 1 ended:") {
			t.Fatalf("result %+v", res)
		}
		telemetrytest.ChildOf(t, telemetrytest.Find(t, rec, "bash job progress"), telemetrytest.Find(t, rec, "invoke_agent").SpanContext())
	})
	t.Run("paused", func(t *testing.T) {
		m := &script{steps: []string{moved, "The build is running.", "never"}}
		hs, _ := setup(t, m)
		done := make(chan []event)
		go func() {
			_, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", TurnID: "t1", Instructions: "x", History: []agent.Message{agent.User("build")}})
			done <- events
		}()
		time.Sleep(1200 * time.Millisecond) // the command has moved, and the model answered
		if code := control(t, hs.URL, "pause", api.ControlRequest{TurnID: "t1"}); code != "" {
			t.Fatalf("pause: %q", code)
		}
		events := <-done
		var res api.TurnResult
		json.Unmarshal([]byte(events[len(events)-1].data), &res)
		if res.Stop != agent.StopPaused || len(res.Messages) != 4 || !res.Messages[3].Notice ||
			res.Messages[3].Content != "[background job 1 was killed before it ended, because the turn was paused: sleep 1.5; echo built]" || len(m.reqs) != 2 {
			t.Fatalf("result %+v, %d model calls", res, len(m.reqs))
		}
	})
}

// control sends a control to the turn in conversation "c", and returns
// the code of its refusal, or "".
func control(t *testing.T, base, action string, body api.ControlRequest) string {
	t.Helper()
	body.ConversationID, body.Action = "c", action
	data, _ := json.Marshal(api.Invocation{Control: &body})
	_, refusal := invoke(t, base, data)
	return refusal.Code
}

// Pause lets the running command finish. A steer is added before the next
// model call. Stop kills the command at once. A control for a different
// turn, or one that ended, is refused as no_turn.
// F-CTL-01 A1, A2, E4.
// F-CTL-02 3, 4, A5.
// F-BOX-02 E3.
func TestControls(t *testing.T) {
	turn := func(t *testing.T, hs *httptest.Server, steps func(), conv string) api.TurnResult {
		t.Helper()
		done := make(chan []event)
		go func() {
			_, events := post(t, hs.URL, api.TurnRequest{ConversationID: conv, TurnID: "t1", Instructions: "x", History: []agent.Message{agent.User("go")}})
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
			if code := control(t, hs.URL, "pause", api.ControlRequest{TurnID: "other"}); code != api.CodeNoTurn {
				t.Errorf("pause of another turn: %q", code)
			}
			if code := control(t, hs.URL, "steer", api.ControlRequest{TurnID: "t1", Content: "only shipped"}); code != "" {
				t.Errorf("steer: %q", code)
			}
			if code := control(t, hs.URL, "pause", api.ControlRequest{TurnID: "t1"}); code != "" {
				t.Errorf("pause: %q", code)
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
			if code := control(t, hs.URL, "stop", api.ControlRequest{TurnID: "t1"}); code != "" {
				t.Errorf("stop: %q", code)
			}
		}, "c")
		if res.Stop != agent.StopStopped || len(res.Messages) != 2 || res.Messages[1].Content != "[killed: the user stopped the turn]" ||
			time.Since(start) > 10*time.Second {
			t.Fatalf("result %+v after %s", res, time.Since(start))
		}
		if code := control(t, hs.URL, "stop", api.ControlRequest{TurnID: "t1"}); code != api.CodeNoTurn {
			t.Fatalf("stop after the turn ended: %q", code)
		}
	})

	// The turn is closed as soon as the model answers with no steer
	// waiting, even though its stream has not ended yet.
	t.Run("closed", func(t *testing.T) {
		r := newRunning("t1", nil, nil)
		env := &turnSandbox{done: make(chan struct{})}
		if add, _ := between(r, env, nil, nil, attacher(env, nil, 0), decider(env, nil, 0))(t.Context(), true); len(add) != 0 || !r.closed {
			t.Fatalf("closed %v after an answer", r.closed)
		}
	})
}

// skillBundle creates a skill with this SKILL.md and files, and returns
// it, under name, as a caller names it, with its bundle.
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
	sk, err := skills.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	ref = sk.Ref(digest)
	ref.Name = name
	return ref, buf.Bytes()
}

// bucket serves bundles at /<sha256 hex>, as a caller's storage does, and
// counts the GETs of each.
type bucket struct {
	*httptest.Server

	mu      sync.Mutex
	bundles map[string][]byte
	gets    map[string]int
}

func newBucket(t *testing.T, bundles ...[]byte) *bucket {
	t.Helper()
	b := &bucket{bundles: map[string][]byte{}, gets: map[string]int{}}
	for _, data := range bundles {
		sum := sha256.Sum256(data)
		b.bundles[hex.EncodeToString(sum[:])] = data
	}
	b.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.gets[r.URL.Path]++
		data, ok := b.bundles[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			w.WriteHeader(http.StatusForbidden) // as an expired signature
			return
		}
		w.Write(data)
	}))
	t.Cleanup(b.Close)
	return b
}

// urls is the SkillURLs source of a caller whose bundles are in b, which
// counts how often it is asked, by skill.
func (b *bucket) urls(asked map[string]int) *client.Source {
	var mu sync.Mutex
	return client.SkillURLs(func(_ context.Context, sk api.Skill) (string, error) {
		mu.Lock()
		asked[sk.Name]++
		mu.Unlock()
		return b.URL + "/" + strings.TrimPrefix(sk.Digest, "sha256:") + "?X-Amz-Signature=secret", nil
	})
}

// toolResults returns the content of each tool message, in order.
func toolResults(msgs []agent.Message) []string {
	var out []string
	for _, m := range msgs {
		if m.Role == agent.RoleTool {
			out = append(out, m.Content)
		}
	}
	return out
}

// A turn's skills are listed in the system prompt, and nothing of them is
// fetched until the model loads one with the skill tool: the runtime asks
// the caller for a URL, fetches the bundle, and places it read-only under
// /skills, and the result is its SKILL.md. A skill that needs a missing
// command is left out; one whose SKILL.md names another skill, and a name
// the turn does not give, fail to load. The next turn has the skills the
// history loaded without loading them again, and without asking the
// caller for a bundle the runtime has.
// F-TURN-01 4, A4.
// F-SKILL-01 A1, E1, E2, E3, E4. F-SKILL-02 A3, E1, E6. F-SKILL-03.
func TestSkills(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	report, reportBundle := skillBundle(t, "report", "---\nname: report\ndescription: >\n  Monthly reports.\n  Use for reports.\n---\nRun scripts/run.sh.\n", map[string]string{"scripts/run.sh": "#!/bin/sh\necho report-ok\n"})
	gone, _ := skillBundle(t, "gone", "---\nname: gone\ndescription: Needs a command.\nmetadata:\n  requires: no-such-command\n---\n", map[string]string{})
	renamed := api.Skill{Name: "renamed", Digest: report.Digest, When: "Renamed."}
	b := newBucket(t, reportBundle)
	m := &script{steps: []string{
		"skill report", "$ ls /skills && /skills/report/scripts/run.sh && touch /skills/report/x", "skill renamed", "skill nope", "ok",
		"$ /skills/report/scripts/run.sh", "ok again",
	}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Cache: t.TempDir(), Origins: []string{b.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	turn := func(history []agent.Message, refs ...api.Skill) api.TurnRequest {
		return api.TurnRequest{ConversationID: "c", Instructions: "x", History: history, Skills: refs}
	}
	asked := map[string]int{}

	first := []agent.Message{agent.User("go")}
	_, res := start(t, hs.URL, turn(first, report, gone, renamed), b.urls(asked))
	if res.Error != "" {
		t.Fatalf("result %+v", res)
	}
	got := toolResults(res.Messages)
	if len(got) != 4 ||
		got[0] != "[loaded into /skills/report; the paths in its SKILL.md are relative to it]\n---\nname: report\ndescription: >\n  Monthly reports.\n  Use for reports.\n---\nRun scripts/run.sh." ||
		got[1] != "report\nreport-ok\ntouch: cannot touch '/skills/report/x': Read-only file system\n[exit code 1]" ||
		!strings.Contains(got[2], `the skill renamed could not be loaded: skill renamed: its SKILL.md names it "report"`) ||
		got[3] != `no skill "nope" in this conversation; the skills are the ones <skills> lists` {
		t.Fatalf("tool results %q", got)
	}
	if len(res.SkillErrors) != 2 || !strings.Contains(res.SkillErrors["renamed"], `names it "report"`) || res.SkillErrors["gone"] != "it needs no-such-command, which this image lacks" {
		t.Fatalf("skill errors %v", res.SkillErrors)
	}
	sys := m.reqs[0].System
	if !strings.HasSuffix(sys, "\n\n- report: Monthly reports. Use for reports.\n- renamed: Renamed.\n</skills>") || strings.Contains(sys, "- gone") {
		t.Fatalf("system prompt:\n%s", sys)
	}
	if asked["report"] != 1 || asked["renamed"] != 0 || b.gets["/"+strings.TrimPrefix(report.Digest, "sha256:")] != 1 {
		t.Fatalf("asked %v, fetched %v", asked, b.gets)
	}

	next := slices.Concat(first, res.Messages, []agent.Message{agent.User("again")})
	_, res = start(t, hs.URL, turn(next, report, gone, renamed), b.urls(asked))
	if got := toolResults(res.Messages); res.Error != "" || len(got) != 1 || got[0] != "report-ok\n[exit code 0]" {
		t.Fatalf("next turn: %q %+v", got, res)
	}
	if asked["report"] != 1 {
		t.Fatalf("asked %v", asked)
	}

	for _, refs := range [][]api.Skill{{report, report}, {{Name: "report", Digest: "sha256:1", When: "x"}}, {{Name: "report", Digest: report.Digest}}} {
		if code, _ := post(t, hs.URL, turn(first, refs...)); code != api.CodeBadRequest {
			t.Errorf("skills %v: code %q", refs, code)
		}
	}
	req := turn(first, report)
	req.Sources = []api.Source{{Name: api.SkillSource, Tools: []source.Tool{{Name: "x"}}}}
	if code, _ := post(t, hs.URL, req); code != api.CodeBadRequest {
		t.Errorf("a source named %s: code %q", api.SkillSource, code)
	}
	none, _ := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}})
	hs2 := httptest.NewServer(none)
	defer hs2.Close()
	if code, _ := post(t, hs2.URL, turn(first, report)); code != api.CodeBadRequest {
		t.Errorf("no store: code %q", code)
	}
}

// A load fails, and the model reads why, when the caller gives a URL at an
// origin the runtime does not fetch from, one the bucket refuses, or an
// error of its own. The error names a URL without its query, which holds
// its signature.
// F-SKILL-02 E3, E4, E5.
func TestSkillLoadFails(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	elsewhere, _ := skillBundle(t, "elsewhere", "---\nname: elsewhere\ndescription: A.\n---\n", map[string]string{})
	expired, _ := skillBundle(t, "expired", "---\nname: expired\ndescription: B.\n---\n", map[string]string{})
	denied, _ := skillBundle(t, "denied", "---\nname: denied\ndescription: C.\n---\n", map[string]string{})
	b := newBucket(t)
	m := &script{steps: []string{"skill elsewhere", "skill expired", "skill denied", "ok"}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Cache: t.TempDir(), Origins: []string{b.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	urls := client.SkillURLs(func(_ context.Context, sk api.Skill) (string, error) {
		switch sk.Name {
		case "elsewhere":
			return "https://elsewhere.example.com/x", nil
		case "expired":
			return b.URL + "/expired?X-Amz-Signature=secret", nil
		default:
			return "", errors.New("no access to this skill")
		}
	})
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Skills: []api.Skill{elsewhere, expired, denied}}, urls)
	got := toolResults(res.Messages)
	if len(got) != 3 ||
		got[0] != "the skill elsewhere could not be loaded: the caller's url for it: https://elsewhere.example.com is not an origin this runtime fetches skills from (SKILLS_ORIGINS)" ||
		got[1] != "the skill expired could not be loaded: fetch "+b.URL+"/expired: 403 Forbidden" ||
		got[2] != "the skill denied could not be loaded: the caller could not give its bundle: no access to this skill" {
		t.Fatalf("tool results %q", got)
	}
	if len(res.SkillErrors) != 3 {
		t.Fatalf("skill errors %v", res.SkillErrors)
	}
}

// A skill named group:name is loaded at /skills/group/name, as the skill
// tool names it, and its SKILL.md gives the name without the group. Only a
// turn with such a skill reads where it is. A skill named as a group of
// the same turn is refused, since both would be one directory.
// F-SKILL-01 A2, E4. F-SKILL-02 8.
func TestGroupedSkills(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	docx, docxBundle := skillBundle(t, "office:docx", "---\nname: docx\ndescription: Word documents.\n---\nRun it.\n", map[string]string{"scripts/run.sh": "#!/bin/sh\necho docx-ok\n"})
	report, reportBundle := skillBundle(t, "report", "---\nname: report\ndescription: Monthly reports.\n---\nRun it.\n", map[string]string{})
	b := newBucket(t, docxBundle, reportBundle)
	m := &script{steps: []string{"skill office:docx", "$ ls /skills /skills/office && /skills/office/docx/scripts/run.sh", "ok", "ok"}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Cache: t.TempDir(), Origins: []string{b.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	turn := func(refs ...api.Skill) api.TurnRequest {
		msg := agent.Message{Role: agent.RoleUser, Content: "go", Skills: []string{refs[0].Name}}
		return api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{msg}, Skills: refs}
	}
	_, res := start(t, hs.URL, turn(docx, report), b.urls(map[string]int{}))
	if res.Error != "" || len(res.SkillErrors) != 0 {
		t.Fatalf("result %+v", res)
	}
	got := toolResults(res.Messages)
	if len(got) != 2 || !strings.HasPrefix(got[0], "[loaded into /skills/office/docx;") || got[1] != "/skills:\noffice\n\n/skills/office:\ndocx\ndocx-ok\n[exit code 0]" {
		t.Fatalf("tool results %q", got)
	}
	req := m.reqs[0]
	if !strings.Contains(req.System, "are in /skills/<name>, or /skills/<group>/<name> for a skill named <group>:<name>, which is read-only.") || !strings.HasSuffix(req.System, "\n\n- office:docx: Word documents.\n- report: Monthly reports.\n</skills>") {
		t.Fatalf("system prompt:\n%s", req.System)
	}
	if got := req.Messages[0].Content; !strings.Contains(got, "\n- office:docx\n") {
		t.Fatalf("chosen: %q", got)
	}

	start(t, hs.URL, turn(report), b.urls(map[string]int{}))
	if strings.Contains(m.reqs[len(m.reqs)-1].System, "<group>") {
		t.Fatal("a turn with no group reads about groups")
	}
	office := api.Skill{Name: "office", Digest: report.Digest, When: "x"}
	if code, _ := post(t, hs.URL, turn(docx, office)); code != api.CodeBadRequest {
		t.Errorf("a skill named as a group: code %q", code)
	}
}

// The catalog shows each skill's when, on one line. A turn whose catalog
// does not fit in the budget is refused before the stream starts.
// F-SKILL-01 7, E7.
func TestSkillCatalogBudget(t *testing.T) {
	list := []api.Skill{{Name: "a", When: "Use when\n  asked for a."}, {Name: "b", When: "B is\n  long."}}
	got := skillsSection(list, false)
	if !strings.HasSuffix(got, "do not pick one silently.\n\n- a: Use when asked for a.\n- b: B is long.\n</skills>") {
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
// F-TURN-01 E8.
// F-SKILL-01 E7.
func TestSkillsOverBudget(t *testing.T) {
	report := api.Skill{Name: "report", Digest: "sha256:" + strings.Repeat("a", 64), When: "Monthly reports, for whenever someone asks for one."}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: &script{}, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Cache: t.TempDir()}, MaxCatalogBytes: 20})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	code, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Skills: []api.Skill{report}})
	if code != api.CodeBadRequest || len(events) != 0 {
		t.Fatalf("code %q, %d events", code, len(events))
	}
}

// Drain refuses new turns, and pauses a turn still running when its wait
// ends: the turn stops once its command finishes and says "paused".
// F-TURN-01 E6.
// F-RUN-02 2, 3, A1.
func TestDrain(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ sleep 1", "never reached"}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	result := make(chan api.TurnResult)
	go func() {
		_, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}})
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
	if code, _ := post(t, hs.URL, api.TurnRequest{ConversationID: "d", Instructions: "x", History: []agent.Message{agent.User("go")}}); code != api.CodeUnavailable {
		t.Errorf("a turn during drain got %q, want unavailable", code)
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

// A user message's chosen skills reach the model as a block before its
// text, and the turn is refused with no stream when the newest message
// chooses a skill the turn does not send, one twice, or one left out. An
// earlier message's are not checked.
// F-TURN-01 E8.
// F-SKILL-01 E5, E6.
func TestChosenSkills(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	report, _ := skillBundle(t, "report", "---\nname: report\ndescription: Monthly reports.\n---\nRun it.\n", map[string]string{})
	gone, _ := skillBundle(t, "gone", "---\nname: gone\ndescription: Needs a command.\nmetadata:\n  requires: no-such-command\n---\n", map[string]string{})
	m := &script{steps: []string{"ok", "ok"}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Cache: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	chose := func(content string, names ...string) agent.Message {
		return agent.Message{Role: agent.RoleUser, Content: content, Skills: names}
	}
	turn := func(history ...agent.Message) api.TurnRequest {
		return api.TurnRequest{ConversationID: "c", Instructions: "x", History: history, Skills: []api.Skill{report, gone}}
	}
	for _, tc := range []struct {
		name string
		msg  agent.Message
	}{
		{"not sent", chose("go", "other")},
		{"twice", chose("go", "report", "report")},
		{"left out", chose("go", "gone")},
	} {
		if code, events := post(t, hs.URL, turn(tc.msg)); code != api.CodeBadRequest || len(events) != 0 {
			t.Errorf("%s: code %q, %d events", tc.name, code, len(events))
		}
	}
	earlier := []agent.Message{chose("hi", "other"), {Role: agent.RoleAssistant, Content: "hello"}, chose("", "report")}
	if code, _ := post(t, hs.URL, turn(earlier...)); code != "" {
		t.Fatalf("refused with %q", code)
	}
	msgs := m.reqs[0].Messages
	want := "<chosen-skills>\nThe user chose these skills for this message. Load each with the skill tool before you start, and follow it:\n- report\n</chosen-skills>"
	if got := msgs[len(msgs)-1].Content; got != want {
		t.Fatalf("the newest message: %q", got)
	}
}

// A turn starts from the version it names and is saved as its To; one
// with no To is not saved, and its harness says the workspace lasts only
// the turn.
// F-TURN-01 A6.
func TestWorkspaceVersions(t *testing.T) {
	m := &script{steps: []string{"ok", "ok", "ok"}}
	hs, ws := setup(t, m)
	result := func(w *api.Workspace) api.TurnResult {
		t.Helper()
		_, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Workspace: w})
		var res api.TurnResult
		json.Unmarshal([]byte(events[len(events)-1].data), &res)
		return res
	}
	saved := "What you leave there is still there in later turns"
	unsaved := "/workspace is for this turn only"

	res := result(savedAs("t1", "t2"))
	if w := res.Workspace; w == nil || w.Restored != api.WorkspaceLocal || w.Version != "t2" || !slices.Equal(ws.saved, []string{"c@t2"}) {
		t.Fatalf("from t1 to t2: %+v, saved %v", w, ws.saved)
	}
	if sys := m.reqs[0].System; !strings.Contains(sys, saved) || strings.Contains(sys, unsaved) {
		t.Fatalf("a saved turn's harness:\n%s", sys)
	}
	for i, w := range []*api.Workspace{nil, {From: &api.WorkspaceVersion{Version: "t2", URL: wsOrigin + "/c/t2"}}} {
		res = result(w)
		if res.Workspace == nil || res.Workspace.Version != "" || len(ws.saved) != 1 {
			t.Fatalf("turn %d with no To: %+v, saved %v", i, res.Workspace, ws.saved)
		}
		if sys := m.reqs[len(m.reqs)-1].System; strings.Contains(sys, saved) || !strings.Contains(sys, unsaved) {
			t.Fatalf("turn %d with no To, the harness:\n%s", i, sys)
		}
	}
}

// failedSave is a workspace store whose saves fail.
type failedSave struct{ dirs }

func (*failedSave) Save(context.Context, string, workspace.Version) (int64, error) {
	return 0, errors.New("the bucket is gone")
}

// F-TURN-01 E5, E11.
func TestTurnLimits(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"Done."}, wait: make(chan struct{})}
	store := &failedSave{dirs{root: t.TempDir()}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: store, WorkspaceOrigins: []string{wsOrigin}, MaxTurns: 1}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	turn := api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}, Workspace: savedAs("", "t1")}
	done := make(chan []event)
	go func() { _, ev := post(t, hs.URL, turn); done <- ev }()
	time.Sleep(300 * time.Millisecond)
	other := turn
	other.ConversationID = "d"
	if code, _ := post(t, hs.URL, other); code != api.CodeUnavailable {
		t.Errorf("a turn past MaxTurns: %q", code)
	}
	close(m.wait)
	ev := <-done
	var res api.TurnResult
	json.Unmarshal([]byte(ev[len(ev)-1].data), &res)
	if res.Stop != agent.StopDone || res.WorkspaceError != "the bucket is gone" || res.Workspace == nil || res.Workspace.Version != "" {
		t.Errorf("a turn whose save failed: %+v", res)
	}
}

// A control is refused when it is malformed, names no running turn, or
// asks what the turn cannot take; a good steer waits in the turn.
// F-CTL-01 3, E1, E2, E3, E4, E5, E6, E7.
// F-ATT-01 E2.
func TestControlRefusals(t *testing.T) {
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: &script{}, Store: &dirs{root: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	r := newRunning("t1", nil, func(error) {})
	srv.mu.Lock()
	srv.busy["c"] = r
	srv.mu.Unlock()
	decision := []api.Decision{{Call: api.Call{Source: "shop", Tool: "refund", Input: json.RawMessage(`{}`)}, Output: json.RawMessage(`{}`)}}
	for name, c := range map[string]struct {
		action string
		body   api.ControlRequest
		code   string
	}{
		"unknown action":           {"resume", api.ControlRequest{TurnID: "t1"}, api.CodeBadRequest},
		"empty steer":              {"steer", api.ControlRequest{TurnID: "t1", Content: " "}, api.CodeBadRequest},
		"files with no content":    {"steer", api.ControlRequest{TurnID: "t1", Decisions: decision, Attachments: []api.Attachment{{Name: "a.txt", URL: "http://x/a"}}}, api.CodeBadRequest},
		"attachment elsewhere":     {"steer", api.ControlRequest{TurnID: "t1", Content: "this", Attachments: []api.Attachment{{Name: "a.txt", URL: "http://x/a"}}}, api.CodeBadRequest},
		"another turn":             {"pause", api.ControlRequest{TurnID: "t2"}, api.CodeNoTurn},
		"a skill it does not send": {"steer", api.ControlRequest{TurnID: "t1", Content: "this", Skills: []string{"docx"}}, api.CodeBadRequest},
		"a good steer":             {"steer", api.ControlRequest{TurnID: "t1", Content: "only today"}, ""},
	} {
		if code := control(t, hs.URL, c.action, c.body); code != c.code {
			t.Errorf("%s: %q, want %q", name, code, c.code)
		}
	}
	if len(r.steers) != 1 || r.steers[0].msg.Content != "only today" {
		t.Errorf("steers %+v", r.steers)
	}
	r.compact = true
	if code := control(t, hs.URL, "steer", api.ControlRequest{TurnID: "t1", Content: "more"}); code != api.CodeBadRequest {
		t.Errorf("a steer of a turn that compacts: %q", code)
	}
	r.close()
	if code := control(t, hs.URL, "pause", api.ControlRequest{TurnID: "t1"}); code != api.CodeNoTurn {
		t.Errorf("a pause of a turn that is ending: %q", code)
	}
}

// Once the model has answered, Between waits for a background call and
// brings its notice; it gives up when the turn's context ends, and a pause
// says which calls it leaves without a result.
// F-CTL-02 A1, A3, A4, E1.
func TestBetweenWaits(t *testing.T) {
	r := newRunning("t1", nil, nil)
	env := &turnSandbox{done: make(chan struct{})}
	b := between(r, env, nil, nil, attacher(env, nil, 0), decider(env, nil, 0))
	r.startBackground("call-1", "shop refund")
	if add, _ := b(t.Context(), false); len(add) != 0 {
		t.Fatalf("while the model works: %+v", add)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		r.endBackground("call-1", agent.Message{Role: agent.RoleUser, Content: "refunded", Notice: true})
	}()
	if add, _ := b(t.Context(), true); len(add) != 1 || add[0].Content != "refunded" || r.closed {
		t.Fatalf("after the answer: %+v, closed %v", add, r.closed)
	}
	r.startBackground("call-2", "shop refund")
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if add, pause := b(ctx, true); add != nil || pause {
		t.Fatalf("once the context ended: %+v, %v", add, pause)
	}
	r.mu.Lock()
	r.setPause()
	r.mu.Unlock()
	if add, pause := b(t.Context(), false); !pause || len(add) != 1 || add[0].Content != msgBackgroundPaused("call-2") {
		t.Fatalf("a pause: %+v, %v", add, pause)
	}
}

// The tunnel passes bytes both ways and a side's end; a connection whose
// dial fails is closed, and a socket that cannot be opened is an error.
// F-RUN-04 2, 3, 4, 5, E1, E2.
func TestTunnel(t *testing.T) {
	up, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()
	go func() {
		for {
			c, err := up.Accept()
			if err != nil {
				return
			}
			data, _ := io.ReadAll(c)
			c.Write(append([]byte("got: "), data...))
			c.Close()
		}
	}()
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	deadAddr := dead.Addr().String()
	dead.Close()
	dir := t.TempDir()
	log := slog.New(slog.DiscardHandler)
	for upstream, want := range map[string]string{up.Addr().String(): "got: hi", deadAddr: ""} {
		path := filepath.Join(dir, fmt.Sprintf("%d.sock", len(want)))
		closeTunnel, err := tunnel(path, upstream, log)
		if err != nil {
			t.Fatal(err)
		}
		c, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		c.Write([]byte("hi"))
		c.(*net.UnixConn).CloseWrite()
		got, _ := io.ReadAll(c)
		c.Close()
		closeTunnel()
		if string(got) != want {
			t.Errorf("through %s: %q, want %q", upstream, got, want)
		}
	}
	if _, err := tunnel(filepath.Join(dir, "none", "p.sock"), up.Addr().String(), log); err == nil {
		t.Error("a socket in a missing directory opened")
	}
}

// F-RUN-01 E6.
func TestNewRefuses(t *testing.T) {
	store := &dirs{root: t.TempDir()}
	for name, cfg := range map[string]Config{
		"no model":          {Store: store},
		"no store":          {Model: &script{}},
		"no bash":           {Model: &script{}, Store: store, Tools: []string{"write"}},
		"an unknown tool":   {Model: &script{}, Store: store, Tools: []string{"bash", "web"}},
		"subagent":          {Model: &script{}, Store: store, Subagent: "all"},
		"fork":              {Model: &script{}, Store: store, Subagent: SubagentTask, SubagentFork: "sometimes"},
		"fork, no subagent": {Model: &script{}, Store: store, SubagentFork: SubagentForkAlways},
		"no max inline":     {Model: &script{}, Store: store, Sandbox: sandbox.Config{MaxInline: -1}},
	} {
		if cfg.Sandbox.MaxInline == 0 {
			cfg.Sandbox.MaxInline = testInline
		}
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
