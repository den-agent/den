package server

import (
	"bytes"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/sandbox"
)

// view shows the model an image file from the sandbox, for a model that
// sees images; the image is stored with its result. Another turn of the
// same conversation, on a model that does not see images, is offered no
// view and reads the image as a line.
// F-BOX-06.
// F-CTX-02 A3; F-CTX-01 A2.
func TestView(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"view chart.png", "a chart"}}
	ws := &dirs{root: t.TempDir()}
	srv, err := New(withTools(Config{
		Sandbox: sandbox.Config{MaxInline: testInline},
		Model:   m, Store: ws, Vision: true,
		NewModel: func(string, string) agent.Model { return m },
	}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	dir, _, _ := ws.Open(t.Context(), "c", nil)
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, 40, 30)))
	os.WriteFile(filepath.Join(dir, "chart.png"), buf.Bytes(), 0o644)

	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("what is chart.png?")}})
	if res.Error != "" || len(res.Messages) != 3 {
		t.Fatalf("%+v", res)
	}
	got := res.Messages[1]
	if len(got.Images) != 1 || got.Images[0].Width != 40 || got.Images[0].Path != "/workspace/chart.png" || got.Content != "[viewed /workspace/chart.png: 40x30]" {
		t.Errorf("view's result %+v", got)
	}
	if !slices.ContainsFunc(m.reqs[0].Tools, func(s agent.ToolSpec) bool { return s.Name == "view" }) {
		t.Error("a model that sees images was not offered view")
	}

	m.reqs, m.steps = nil, []string{"ok"}
	history := append([]agent.Message{agent.User("what is chart.png?")}, res.Messages...)
	_, res = start(t, hs.URL, api.TurnRequest{
		ConversationID: "c", Instructions: "x", Model: "blind",
		History: append(history, agent.User("and now?")),
	})
	if res.Error != "" {
		t.Fatal(res.Error)
	}
	req := m.reqs[0]
	if slices.ContainsFunc(req.Tools, func(s agent.ToolSpec) bool { return s.Name == "view" }) {
		t.Error("a model that does not see images was offered view")
	}
	if seen := req.Messages[2]; len(seen.Images) > 0 {
		t.Errorf("a model that does not see images got %+v", seen)
	}
}
