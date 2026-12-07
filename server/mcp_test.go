package server

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/client/mcpsource"
	"github.com/den-agent/harness/telemetry"
	"github.com/den-agent/harness/telemetry/telemetrytest"
)

// An MCP server's tools run as a source: the model reads a text result as
// a JSON string, and the server's handler is in the turn's trace, under
// the call the caller's client makes.
// F-CLIENT-05. F-CLIENT-06 2. R-CLIENT-04.
func TestMCPSource(t *testing.T) {
	rec := telemetrytest.Record(t)
	var parent trace.SpanContext
	srv := mcp.NewServer(&mcp.Implementation{Name: "tickets", Version: "1"}, nil)
	srv.AddTool(&mcp.Tool{Name: "find", Description: "Find a ticket.", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}}},
		func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			carrier := map[string]string{}
			for k, v := range req.Params.Meta {
				if s, ok := v.(string); ok {
					carrier[k] = s
				}
			}
			parent = trace.SpanContextFromContext(telemetry.Extract(context.Background(), carrier))
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "# T-1\nstatus: open"}}}, nil
		})
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tickets, skipped, err := mcpsource.New(t.Context(), "tickets", cs)
	if err != nil || len(skipped) > 0 {
		t.Fatal(err, skipped)
	}

	m := &script{steps: []string{"$ tickets find id=T-1", "ok"}}
	hs, _ := setup(t, m)
	stream, err := (&client.Client{URL: hs.URL + "/invocations"}).Start(t.Context(),
		api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}, tickets)
	if err != nil {
		t.Fatal(err)
	}
	var out string
	for e := range stream.Events() {
		if e.Type == agent.EventToolResult {
			out = e.Output
		}
	}
	if _, err := stream.Result(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"# T-1\nstatus: open"`) {
		t.Errorf("the model read %q, not the text as a JSON string", out)
	}
	call := telemetrytest.Find(t, rec, "tools/call find")
	telemetrytest.ChildOf(t, call, telemetrytest.Find(t, rec, "execute_tool find").SpanContext())
	if parent.SpanID() != call.SpanContext().SpanID() {
		t.Error("the server's handler did not get the call's trace context")
	}
}
