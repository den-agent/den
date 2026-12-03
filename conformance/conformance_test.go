package conformance

import (
	"context"
	"flag"
	"log/slog"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/openai"
	"github.com/den-agent/harness/sandbox"
	"github.com/den-agent/harness/server"
	"github.com/den-agent/harness/skills"
)

var update = flag.Bool("update", false, "rewrite cases/*.golden.json from den")

// toolCommand is agent-tool, built for the test. The image has it at
// server.DefaultToolCommand.
var toolCommand string

func TestMain(m *testing.M) {
	sandbox.MaybeSupervise() // the sandbox runs the test binary as its supervisor
	// Not under /tmp: the sandbox mounts the directory where it is, and a
	// turn's /tmp must start empty, as it does in the image.
	cache, err := os.UserCacheDir()
	if err != nil {
		panic(err)
	}
	dir, err := os.MkdirTemp(cache, "den-conformance-")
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
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// TestDen runs the cases against den, configured as cmd/agent is with
// every setting at its default, and writes or checks their golden files.
func TestDen(t *testing.T) {
	cases, err := Cases()
	if err != nil {
		t.Fatal(err)
	}
	g := &Gateway{}
	gw := httptest.NewServer(g.Handler())
	defer gw.Close()
	g.URL = gw.URL
	target := den(t, gw.URL)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			got, err := Run(ctx, target, g, c)
			if err != nil {
				t.Fatal(err)
			}
			if *update {
				data, err := Encode(got)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(GoldenPath(c), data, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err := Check(c, got); err != nil {
				t.Error(err)
			}
		})
	}
}

// den serves a den runtime whose model gateway is at gateway, built as
// cmd/agent builds it from an environment with only MODEL_BASE_URL,
// SKILLS_ORIGINS, ATTACHMENT_ORIGINS, EGRESS and EGRESS_UPSTREAM set, and returns its invocation URL. Workspaces stay in a local directory
// instead of the object store, and agent-tool is the one built for the
// test, mounted read-only as the image has it.
func den(t *testing.T, gateway string) string {
	t.Helper()
	root := t.TempDir()
	srv, err := server.New(server.Config{
		NewModel: func(model, key string) agent.Model {
			return &openai.Model{BaseURL: gateway + "/v1", APIKey: key, Model: model}
		},
		Store:             localStore(filepath.Join(root, "workspaces")),
		ToolCommand:       toolCommand,
		Sandbox:           sandbox.Config{ReadOnly: []string{filepath.Dir(toolCommand)}},
		WorkspaceLimit:    1 << 30,
		Skills:            &skills.Store{Cache: filepath.Join(root, "skills"), Origins: []string{gateway}},
		AttachmentOrigins: []string{gateway},
		Egress:            true,
		EgressDial: func(ctx context.Context, _ string, _ int) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", strings.TrimPrefix(gateway, "http://"))
		},
		MaxTurns:    16,
		MaxDeadline: 30 * time.Minute,
		ExpireDays:  7,
		Log:         slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	t.Cleanup(hs.Close)
	return hs.URL + "/invocations"
}

// localStore keeps workspaces in a local directory.
type localStore string

func (s localStore) Open(_ context.Context, id string) (string, error) {
	dir := filepath.Join(string(s), id)
	return dir, os.MkdirAll(dir, 0o755)
}

func (localStore) Save(context.Context, string) error { return nil }
