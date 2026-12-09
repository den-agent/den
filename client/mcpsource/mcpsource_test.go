package mcpsource

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/den-agent/den/client"
	"github.com/den-agent/den/plugin"
)

var object = json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`)

// text answers with the content given.
func text(content ...mcp.Content) mcp.ToolHandler {
	return func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: content}, nil
	}
}

// Connect returns a session to a server with tools, run in memory.
func Connect(t *testing.T, tools map[*mcp.Tool]mcp.ToolHandler) *mcp.ClientSession {
	t.Helper()
	srv := mcp.NewServer(&mcp.Implementation{Name: "tickets", Version: "1"}, nil)
	for tl, h := range tools {
		srv.AddTool(tl, h)
	}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// find returns the tool named name.
func find(t *testing.T, tools []client.Tool, name string) client.Tool {
	t.Helper()
	for _, tl := range tools {
		if tl.Spec.Name == name {
			return tl
		}
	}
	t.Fatalf("no tool %s", name)
	return client.Tool{}
}

// F-CLIENT-05 2, A1. F-CLIENT-06 4, A2, E3. R-CLIENT-04, R-CLIENT-05.
func TestNew(t *testing.T) {
	long := "Find a ticket by its id, with its status, its owner and every comment on it, newest first. " + strings.Repeat("More words. ", 30) + "\nUse it before you answer."
	cs := Connect(t, map[*mcp.Tool]mcp.ToolHandler{
		{Name: "find", Description: long, InputSchema: object}:            text(&mcp.TextContent{Text: "# T-1\nstatus: open\n"}),
		{Name: "list", Description: "List tickets.", InputSchema: object}: text(&mcp.TextContent{Text: ` [{"id":"T-1"}] `}),
		{Name: "count", Description: "Count.", InputSchema: object}:       text(&mcp.TextContent{Text: "3"}),
		{Name: "stats", Description: "Stats.", InputSchema: object, OutputSchema: map[string]any{"type": "object", "properties": map[string]any{"open": map[string]any{"type": "integer"}}}}: func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"open": 3}, Content: []mcp.Content{&mcp.TextContent{Text: `{"open":3}`}}}, nil
		},
		{Name: "close", Description: "Close a ticket.", InputSchema: object}: func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "T-9 does not exist"}}}, nil
		},
		{Name: "shot", Description: "A screenshot.", InputSchema: object}: text(&mcp.TextContent{Text: "the page:"}, &mcp.ImageContent{MIMEType: "image/png", Data: []byte("png")}),
		{Name: "nothing", Description: "Nothing.", InputSchema: object}:   text(),
		{Name: "help", Description: "Help.", InputSchema: object}:         text(),
		{Name: "1st", Description: "First.", InputSchema: object}:         text(),
	})
	tools, skipped, err := list(t.Context(), "tickets", cs)
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 2 || !strings.Contains(skipped[0].Why+skipped[1].Why, "name") {
		t.Errorf("skipped %+v", skipped)
	}
	for _, c := range []struct{ tool, want, err string }{
		{"find", `"# T-1\nstatus: open\n"`, ""},
		{"list", `[{"id":"T-1"}]`, ""},
		{"count", `"3"`, ""},
		{"stats", `{"open":3}`, ""},
		{"close", "", "T-9 does not exist"},
		{"shot", `"the page:\n\n[an image, image/png, 3 bytes, not shown]"`, ""},
		{"nothing", "", ""},
	} {
		res, err := find(t, tools, c.tool).Run(t.Context(), json.RawMessage(`{"id":"T-1"}`))
		if got := string(res.JSON); got != c.want || (err == nil) != (c.err == "") || (err != nil && err.Error() != c.err) {
			t.Errorf("%s: %s, %v; want %s, %s", c.tool, got, err, c.want, c.err)
		}
	}
	spec := find(t, tools, "find").Spec
	if !strings.HasPrefix(spec.Summary, "Find a ticket by its id") || len(spec.Summary) > maxSummary+3 || spec.Description != long {
		t.Errorf("find's summary %q, description %q", spec.Summary, spec.Description)
	}
	if spec := find(t, tools, "list").Spec; spec.Summary != "List tickets." || spec.Description != "" {
		t.Errorf("list's spec %+v", spec)
	}
	if spec := find(t, tools, "stats").Spec; spec.OutputSchema == nil {
		t.Error("stats lost its output schema")
	}
}

// With Upload, a result's images and blobs are files the runtime
// fetches, named for the tool, and the rest of the result is as it would
// be without them. A file upload fails for stays a line.
// F-CLIENT-06 3, A1.
func TestUpload(t *testing.T) {
	blob := &mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "file:///exports/sales.xlsx", MIMEType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", Blob: []byte("xlsx")}}
	cs := Connect(t, map[*mcp.Tool]mcp.ToolHandler{
		{Name: "shot", Description: "A screenshot.", InputSchema: object}:    text(&mcp.TextContent{Text: `{"url":"/home"}`}, &mcp.ImageContent{MIMEType: "image/png", Data: []byte("png")}),
		{Name: "pages", Description: "Two pages.", InputSchema: object}:      text(&mcp.ImageContent{MIMEType: "image/jpeg", Data: []byte("1")}, &mcp.ImageContent{MIMEType: "image/jpeg", Data: []byte("2")}),
		{Name: "export", Description: "An export.", InputSchema: object}:     text(blob),
		{Name: "broken", Description: "Fails to save.", InputSchema: object}: text(&mcp.ImageContent{MIMEType: "image/gif", Data: []byte("gif")}),
	})
	var saved []string
	tools, _, err := list(t.Context(), "tickets", cs, Upload(func(_ context.Context, name, mediaType string, data []byte) (string, error) {
		if mediaType == "image/gif" {
			return "", errors.New("the bucket is down")
		}
		saved = append(saved, name+" "+mediaType+" "+string(data))
		return "https://bucket.example/" + name + "?sig=x", nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ tool, json, files string }{
		{"shot", `{"url":"/home"}`, "shot.png"},
		{"pages", "", "pages-1.jpg pages-2.jpg"},
		{"export", "", "sales.xlsx"},
		{"broken", `"[an image, image/gif, 3 bytes, not shown]"`, ""},
	} {
		res, err := find(t, tools, c.tool).Run(t.Context(), json.RawMessage(`{}`))
		var names []string
		for _, a := range res.Attachments {
			if a.URL != "https://bucket.example/"+a.Name+"?sig=x" || !strings.HasPrefix(a.Digest, "sha256:") {
				t.Errorf("%s: attachment %+v", c.tool, a)
			}
			names = append(names, a.Name)
		}
		if err != nil || string(res.JSON) != c.json || strings.Join(names, " ") != c.files {
			t.Errorf("%s: %s, %v, %v; want %s, %s", c.tool, res.JSON, names, err, c.json, c.files)
		}
	}
	if len(saved) != 4 || saved[0] != "shot.png image/png png" {
		t.Errorf("saved %v", saved)
	}
}

// F-CLIENT-06 1, E1.
func TestGate(t *testing.T) {
	ran := false
	cs := Connect(t, map[*mcp.Tool]mcp.ToolHandler{
		{Name: "close", Description: "Close.", InputSchema: object, Annotations: &mcp.ToolAnnotations{DestructiveHint: new(true)}}: func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			ran = true
			return &mcp.CallToolResult{}, nil
		},
	})
	tools, _, err := list(t.Context(), "tickets", cs, Gate(func(_ context.Context, tl *mcp.Tool, input json.RawMessage) error {
		if tl.Annotations != nil && tl.Annotations.DestructiveHint != nil && *tl.Annotations.DestructiveHint {
			return client.Declined("closing " + string(input) + " needs a person")
		}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = find(t, tools, "close").Run(t.Context(), json.RawMessage(`{"id":"T-1"}`))
	if d, ok := errors.AsType[*client.DeclinedError](err); !ok || !strings.Contains(d.Reason, "T-1") || ran {
		t.Errorf("%v, ran %v", err, ran)
	}
}

// A gate leaves a call that may change something for a person to decide
// later, and the caller carries it out once approved with Source.Run,
// which the gate lets through by a value in ctx.
// F-CLIENT-06 E1.
func TestGateAwaiting(t *testing.T) {
	type approved struct{}
	var ran []string
	cs := Connect(t, map[*mcp.Tool]mcp.ToolHandler{
		{Name: "list", Description: "List.", InputSchema: object, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}: text(&mcp.TextContent{Text: `[]`}),
		{Name: "close", Description: "Close.", InputSchema: object}: func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			ran = append(ran, string(req.Params.Arguments))
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"closed":"T-1"}`}}}, nil
		},
	})
	src, _, err := New(t.Context(), "tickets", cs, Gate(func(ctx context.Context, tl *mcp.Tool, _ json.RawMessage) error {
		if (tl.Annotations != nil && tl.Annotations.ReadOnlyHint) || ctx.Value(approved{}) != nil {
			return nil
		}
		return client.Awaiting(json.RawMessage(`{"request_id":"A-1"}`))
	}))
	if err != nil {
		t.Fatal(err)
	}
	res, err := src.Run(t.Context(), "list", json.RawMessage(`{}`))
	if err != nil || string(res.JSON) != `[]` {
		t.Errorf("list: %s, %v", res.JSON, err)
	}
	_, err = src.Run(t.Context(), "close", json.RawMessage(`{"id":"T-1"}`))
	if a, ok := errors.AsType[*client.AwaitingError](err); !ok || string(a.Output) != `{"request_id":"A-1"}` || len(ran) != 0 {
		t.Fatalf("awaiting: %v, ran %v", err, ran)
	}
	res, err = src.Run(context.WithValue(t.Context(), approved{}, true), "close", json.RawMessage(`{"id":"T-1"}`))
	if err != nil || string(res.JSON) != `{"closed":"T-1"}` || len(ran) != 1 || ran[0] != `{"id":"T-1"}` {
		t.Errorf("approved: %s, %v, ran %v", res.JSON, err, ran)
	}
}

// Background marks the named tools only.
func TestBackground(t *testing.T) {
	cs := Connect(t, map[*mcp.Tool]mcp.ToolHandler{
		{Name: "export", Description: "Export.", InputSchema: object}: text(),
		{Name: "list", Description: "List.", InputSchema: object}:     text(),
	})
	tools, _, err := list(t.Context(), "tickets", cs, Background("export"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools {
		if tl.Spec.Background != (tl.Spec.Name == "export") {
			t.Errorf("%s: background %v", tl.Spec.Name, tl.Spec.Background)
		}
	}
}

// A call the server does not answer, because its session has closed, is
// the call's error.
// F-CLIENT-06 E2.
func TestServerGone(t *testing.T) {
	cs := Connect(t, map[*mcp.Tool]mcp.ToolHandler{{Name: "list", Description: "List.", InputSchema: object}: text()})
	tools, _, err := list(t.Context(), "tickets", cs)
	if err != nil {
		t.Fatal(err)
	}
	_ = cs.Close()
	if _, err := find(t, tools, "list").Run(t.Context(), json.RawMessage(`{}`)); err == nil || !strings.HasPrefix(err.Error(), "tickets list: ") {
		t.Errorf("a closed session: %v", err)
	}
}

// F-CLIENT-07 2, 3, E1, E2, E3, E4.
func TestTransport(t *testing.T) {
	vars := func(name string) (string, bool) {
		v, ok := map[string]string{"TOKEN": "s3cret", "CLAUDE_PLUGIN_ROOT": "/plugins/x"}[name]
		return v, ok
	}
	var argv, env []string
	run := func(_ context.Context, a, e []string) *exec.Cmd {
		argv, env = a, e
		return exec.Command("true")
	}
	_, err := Transport(t.Context(), plugin.MCPServer{Name: "s", Transport: "stdio", Command: []string{"node", "${CLAUDE_PLUGIN_ROOT}/server.js"}, Env: map[string]string{"KEY": "${TOKEN}", "MODE": "${MODE:-fast}"}}, Options{Vars: vars, Run: run})
	if err != nil || strings.Join(argv, " ") != "node /plugins/x/server.js" || strings.Join(env, " ") != "KEY=s3cret MODE=fast" {
		t.Errorf("%v %q %q", err, argv, env)
	}
	if _, err = Transport(t.Context(), plugin.MCPServer{Name: "s", Transport: "stdio", Command: []string{"x"}}, Options{}); !errors.Is(err, ErrNoRun) {
		t.Errorf("stdio with no Run: %v", err)
	}
	_, err = Transport(t.Context(), plugin.MCPServer{Name: "s", Transport: "http", URL: "https://x/mcp", Headers: map[string]string{"Authorization": "Bearer ${OTHER}"}}, Options{Vars: vars})
	if err == nil || !strings.Contains(err.Error(), "OTHER") || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("a missing variable: %v", err)
	}
	if _, err = Transport(t.Context(), plugin.MCPServer{Name: "s", Transport: "stdio"}, Options{Run: run}); err == nil || !strings.Contains(err.Error(), "no command") {
		t.Errorf("stdio with no command: %v", err)
	}
	if _, err = Transport(t.Context(), plugin.MCPServer{Name: "s", Transport: "ws"}, Options{}); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Errorf("an unknown transport: %v", err)
	}
}
