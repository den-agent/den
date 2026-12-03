package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/skills"
	"github.com/den-agent/harness/source"
	"github.com/den-agent/harness/workspace"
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
func TestCallFile(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	write := `mkdir -p work/weekly-report/scripts && cd work && ` +
		`printf -- '---\nname: weekly-report\ndescription: Builds the weekly report.\n---\n1. Run the script.\n' > weekly-report/SKILL.md && ` +
		`echo 'print(1)' > weekly-report/scripts/build.py && printf 'a,b\n1,2\n' > /workspace/report.csv && ` +
		`portal send name=weekly-report doc=../report.csv`
	m := &script{steps: []string{"$ " + write, "Sent."}}
	srv, err := New(withTools(Config{Model: m, Store: &dirs{root: t.TempDir()}}))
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
// are one that does not exist and one over the cap: the model reads why,
// and the call does not go out.
func TestCallFileRefused(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	cases := []struct{ cmd, want string }{
		{"portal send name=../etc doc=x", "/etc is not in /workspace"},
		{"ln -sf /etc out && portal send name=out doc=x", "/workspace/out is not in /workspace"},
		{"ln -sf /etc/hostname h && mkdir -p d && portal send name=d doc=h", "/workspace/h is not in /workspace"},
		{"mkdir -p d && portal send name=d doc=missing.txt", "there is no file or directory at /workspace/missing.txt"},
		{"mkdir -p d && head -c 2000 /dev/urandom > big && portal send name=d doc=big", "is over 1000 bytes"},
	}
	for _, c := range cases {
		m := &script{steps: []string{"$ " + c.cmd, "Done."}}
		srv, err := New(withTools(Config{Model: m, Store: &dirs{root: t.TempDir()}, MaxCallFileBytes: 1000}))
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
	for _, want := range []string{"- createSkill name=path note?: Save a skill.", "A field marked =path takes a file or a directory in /workspace"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	plain, _ := openSources([]api.Source{{Name: "shop", Tools: []source.Tool{client.NewTool("list", "List.", func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil }).Spec}}})
	if strings.Contains(toolsSection(plain), "=path") {
		t.Error("a list without a path field explains =path")
	}
	if !bytes.Contains(tl.Spec.InputSchema, []byte(`"format":"workspace-path"`)) {
		t.Errorf("schema: %s", tl.Spec.InputSchema)
	}
}
