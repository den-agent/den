package server

import (
	"bytes"
	"context"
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
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/skills"
	"github.com/den-agent/den/source"
	"github.com/den-agent/den/workspace"
)

// got is what the send tool's handler downloaded.
type got struct {
	mu   sync.Mutex
	dir  string // the directory, unpacked
	doc  []byte
	errs []string
}

// sendSource has send, whose two fields take workspace files, and whose
// handler downloads both.
func sendSource(t *testing.T, g *got) *client.Source {
	t.Helper()
	type in struct {
		Name client.File `json:"name"`
		Doc  client.File `json:"doc"`
	}
	return client.NewSource("portal", client.NewTool("send", "Send a directory and a file.", func(ctx context.Context, i in) (struct{}, error) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if !i.Name.IsDir() || i.Doc.IsDir() {
			g.errs = append(g.errs, "types: "+i.Name.Type+", "+i.Doc.Type)
		}
		r, err := i.Name.Open(ctx)
		if err != nil {
			return struct{}{}, err
		}
		g.dir = t.TempDir()
		err = workspace.Extract(r, g.dir, workspace.Limits{})
		_ = r.Close()
		if err != nil {
			return struct{}{}, err
		}
		r, err = i.Doc.Open(ctx)
		if err != nil {
			return struct{}{}, err
		}
		g.doc, err = io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			return struct{}{}, err
		}
		bad := client.File{ID: "f-99", Digest: i.Doc.Digest}
		if _, err := bad.Open(ctx); err == nil || !strings.Contains(err.Error(), "has no file") {
			g.errs = append(g.errs, "a file the call does not have: "+errText(err))
		}
		return struct{}{}, nil
	}))
}

func errText(err error) string {
	if err == nil {
		return "no error"
	}
	return err.Error()
}

// A field marked as a workspace path gives the caller the file, not the
// path: a directory packed as a skill bundle is, a file as it is, both
// taken when the model called and downloaded by the handler. A relative
// path is from the command's directory.
// F-CALL-05. F-CALL-06 E4.
func TestCallFile(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	write := `mkdir -p work/weekly-report/scripts && cd work && ` +
		`printf -- '---\nname: weekly-report\ndescription: Builds the weekly report.\n---\n1. Run the script.\n' > weekly-report/SKILL.md && ` +
		`echo 'print(1)' > weekly-report/scripts/build.py && printf 'a,b\n1,2\n' > /workspace/report.csv && ` +
		`portal send name=weekly-report doc=../report.csv`
	m := &script{steps: []string{"$ " + write, "Sent."}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	g := &got{}
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}, sendSource(t, g))
	if res.Stop != agent.StopDone || len(g.errs) > 0 {
		t.Fatalf("stop %q, errors %v, messages %+v", res.Stop, g.errs, res.Messages)
	}
	if out := res.Messages[1].Content; !strings.HasPrefix(out, "portal send: ok, no result") {
		t.Fatalf("the call's result: %q", out)
	}
	if string(g.doc) != "a,b\n1,2\n" {
		t.Fatalf("the file: %q", g.doc)
	}
	sk, err := skills.Read(g.dir)
	if err != nil || sk.Name != "weekly-report" {
		t.Fatalf("the directory is not the skill: %+v %v", sk, err)
	}
	if data, err := os.ReadFile(filepath.Join(g.dir, "scripts", "build.py")); err != nil || string(data) != "print(1)\n" {
		t.Fatalf("scripts/build.py: %q %v", data, err)
	}
}

// A path outside the workspace, through .. or a link, is refused, and so
// are an empty one, one that does not exist, one that is not a file or a
// directory and one over the cap: the model reads why, and the call does
// not go out. The cap leaves room for the empty directory each case sends
// beside the refused field, which packs to its tar header and footer.
// F-CALL-05 E3, E4, E5, E6, E7. F-CALL-02 E6.
func TestCallFileRefused(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	cases := []struct{ cmd, want string }{
		{"portal send name=../etc doc=x", "/etc is not in /workspace"},
		{"ln -sf /etc out && portal send name=out doc=x", "/workspace/out is not in /workspace"},
		{"ln -sf /etc/hostname h && mkdir -p d && portal send name=d doc=h", "/workspace/h is not in /workspace"},
		{"mkdir -p d && portal send name=d doc=missing.txt", "there is no file or directory at /workspace/missing.txt"},
		{"mkdir -p d && portal send name=d doc=", "field doc takes the path of a file or a directory in /workspace, and is empty"},
		{"mkdir -p d && mkfifo p && portal send name=d doc=p", "/workspace/p is not a file or a directory"},
		{"mkdir -p d && head -c 5000 /dev/urandom > big && portal send name=d doc=big", "field doc: /workspace/big is over 4KB"},
	}
	for _, c := range cases {
		m := &script{steps: []string{"$ " + c.cmd, "Done."}}
		srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, MaxCallFileBytes: 4 << 10}))
		if err != nil {
			t.Fatal(err)
		}
		hs := httptest.NewServer(srv)
		calls := 0
		src := client.NewSource("portal", client.NewTool("send", "Send.", func(context.Context, struct {
			Name client.File `json:"name"`
			Doc  client.File `json:"doc"`
		},
		) (struct{}, error) {
			calls++
			return struct{}{}, errors.New("should not be called")
		}))
		_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}, src)
		hs.Close()
		out := res.Messages[1].Content
		if calls != 0 || !strings.Contains(out, c.want) || !strings.HasSuffix(out, "[exit code 1]") {
			t.Errorf("%s: %d calls, result %q; want %q", c.cmd, calls, out, c.want)
		}
	}
}

// The tool list marks a field that takes a file, and the tools section
// says what it means, only when a tool has one.
// F-CALL-01. R-CALL-14.
func TestPathHint(t *testing.T) {
	type in struct {
		Name client.File `json:"name"`
		Note string      `json:"note,omitempty"`
	}
	tl := client.NewTool("createSkill", "Save a skill.", func(context.Context, in) (struct{}, error) { return struct{}{}, nil })
	src, problem := openSources([]api.Source{{Name: "portal", Tools: []source.Tool{tl.Spec}}})
	if problem != "" {
		t.Fatal(problem)
	}
	text := toolsSection(src)
	for _, want := range []string{"- createSkill {name: path, note?: string}: Save a skill.", "A field of type `path` takes a file or a directory in /workspace"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	plain, _ := openSources([]api.Source{{Name: "shop", Tools: []source.Tool{client.NewTool("list", "List.", func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil }).Spec}}})
	if strings.Contains(toolsSection(plain), "type `path`") {
		t.Error("a list without a path field explains path")
	}
	if !bytes.Contains(tl.Spec.InputSchema, []byte(`"format":"workspace-path"`)) {
		t.Errorf("schema: %s", tl.Spec.InputSchema)
	}
}

// A call's result, or a download of its file, is refused when no such
// turn runs, the call does not wait, or it already has its result; a file
// whose copy is gone is refused too.
// F-CALL-03 E1, E2, E3. F-CALL-06 E2, E3, E5.
func TestCallResultRefused(t *testing.T) {
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: &script{}, Store: &dirs{root: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	run := newRunning("t", nil, nil)
	run.calls["call-1"] = make(chan api.CallResult, 1)
	run.files["call-1"] = map[string]callFile{"f-1": {File: api.File{ID: "f-1"}, local: filepath.Join(t.TempDir(), "gone")}}
	srv.busy["c"] = run
	code := func(answer func(w http.ResponseWriter)) string {
		rec := httptest.NewRecorder()
		answer(rec)
		var e api.Error
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		return e.Code
	}
	result := func(conversation, call string) string {
		return code(func(w http.ResponseWriter) {
			srv.callResult(t.Context(), w, api.CallResult{ConversationID: conversation, TurnID: "t", CallID: call})
		})
	}
	file := func(conversation, call, id string) string {
		return code(func(w http.ResponseWriter) {
			srv.callFileServe(t.Context(), w, api.CallFile{ConversationID: conversation, TurnID: "t", CallID: call, File: id})
		})
	}
	for _, c := range []struct{ name, got, want string }{
		{"file, no turn", file("other", "call-1", "f-1"), api.CodeNoTurn},
		{"file, not waiting", file("c", "call-9", "f-1"), api.CodeNoCall},
		{"file gone", file("c", "call-1", "f-1"), api.CodeNoCall},
		{"result, no turn", result("other", "call-1"), api.CodeNoTurn},
		{"result, not waiting", result("c", "call-9"), api.CodeNoCall},
		{"result", result("c", "call-1"), ""},
		{"result, twice", result("c", "call-1"), api.CodeNoCall},
	} {
		if c.got != c.want {
			t.Errorf("%s: code %q, want %q", c.name, c.got, c.want)
		}
	}
}

// The broker answers a source or a tool it does not have, an input over
// its cap and one that breaks the tool's schema without asking the
// caller.
// F-CALL-02 E3, E4, E5. F-CALL-08 2, E2.
func TestBrokerRefuses(t *testing.T) {
	sources, problem := openSources([]api.Source{{Name: "shop", Tools: []source.Tool{{
		Name: "getOrder", InputSchema: []byte(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
	}}}})
	if problem != "" {
		t.Fatal(problem)
	}
	asked := 0
	b := &broker{
		sources: sources, turn: newRunning("t", nil, nil), ctx: t.Context(), span: trace.SpanFromContext(t.Context()),
		emit: func(string, any) { asked++ }, log: slog.New(slog.DiscardHandler),
	}
	sock := filepath.Join(t.TempDir(), "tools.sock")
	closeBroker, err := b.serve(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBroker()
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	do := func(method, path, body string) (int, string) {
		req, _ := http.NewRequestWithContext(t.Context(), method, "http://broker"+path, strings.NewReader(body))
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(data)
	}
	for _, c := range []struct {
		method, path, body, want string
		status                   int
	}{
		{"GET", "/v1/sources/shop", "", `{"tools":[{"name":"getOrder"`, http.StatusOK},
		{"GET", "/v1/sources/mail", "", `no tool source "mail" in this conversation`, http.StatusNotFound},
		{"POST", "/v1/sources/shop/tools/cancelOrder", "{}", `shop has no tool "cancelOrder"; run shop to list its tools`, http.StatusNotFound},
		{"POST", "/v1/sources/shop/tools/getOrder", strings.Repeat(" ", maxInput+1), "too large", http.StatusBadRequest},
		{"POST", "/v1/sources/shop/tools/getOrder", `{"id": 7}`, "id", http.StatusBadRequest},
	} {
		if status, body := do(c.method, c.path, c.body); status != c.status || !strings.Contains(body, c.want) {
			t.Errorf("%s %s: %d %q, want %d %q", c.method, c.path, status, body, c.status, c.want)
		}
	}
	if asked != 0 {
		t.Errorf("the caller was asked %d times", asked)
	}
}

// TestCatalog checks that a tool list past catalogBudget keeps every line
// and ends with the line that the sources are commands, and that a small
// one does not.
// R-CALL-15.
func TestCatalog(t *testing.T) {
	many := func(name string, n int) api.Source {
		src := api.Source{Name: name}
		for i := range n {
			src.Tools = append(src.Tools, source.Tool{
				Name: fmt.Sprintf("tool%d", i), Summary: strings.Repeat("Does one thing to a record. ", 8),
				InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
			})
		}
		return src
	}
	big, problem := openSources([]api.Source{many("big", 80), many("small", 5)})
	if problem != "" {
		t.Fatal(problem)
	}
	const last = "is a command in bash"
	text := toolsSection(big)
	if !strings.Contains(text, "\n- tool79 {id: string}:") || !strings.Contains(text, "Each of `big`, `small` "+last) {
		t.Errorf("a large list:\n%s", text)
	}
	if i := strings.LastIndex(text, "\n\nEach of"); i >= 0 {
		golden(t, "tools-large-end", text[i:])
	}
	small, _ := openSources([]api.Source{many("small", 5)})
	if strings.Contains(toolsSection(small), last) {
		t.Error("a small list ends with the line")
	}
}

// R-CALL-14: types show their nested fields while the tool list stays
// within the budget, and past it results show their top-level fields
// before inputs lose any.
func TestCatalogShapes(t *testing.T) {
	fields := make([]string, 0, 40)
	for i := range 40 {
		fields = append(fields, fmt.Sprintf(`"field%02d":{"type":"string"}`, i))
	}
	out := json.RawMessage(`{"type":"object","required":["rows"],"properties":{"rows":{"type":"array","items":{"type":"object","properties":{` + strings.Join(fields, ",") + `}}}}}`)
	in := json.RawMessage(`{"type":"object","properties":{"where":{"type":"object","properties":{"col":{"type":"string"}}}}}`)
	many := func(n int) api.Source {
		src := api.Source{Name: "db"}
		for i := range n {
			src.Tools = append(src.Tools, source.Tool{Name: fmt.Sprintf("query%d", i), Summary: "Rows of a table.", InputSchema: in, OutputSchema: out})
		}
		return src
	}
	few, _ := openSources([]api.Source{many(3)})
	if text := toolsSection(few); !strings.Contains(text, "query2 {where?: {col?: string}} → {rows: {field00?: string, ") {
		t.Errorf("a small list:\n%s", text)
	}
	lots, _ := openSources([]api.Source{many(60)})
	if text := toolsSection(lots); !strings.Contains(text, "query59 {where?: {col?: string}} → {rows: object[]}: Rows of a table.") {
		t.Errorf("a large list:\n%.2000s", text)
	}
	more, _ := openSources([]api.Source{many(280)})
	if text := toolsSection(more); !strings.Contains(text, "- query279 {where?: {col?: string}}: Rows of a table.\n") {
		t.Errorf("a list past the budget with results:\n%.2000s", text)
	}
}
