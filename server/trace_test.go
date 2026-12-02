package server

import (
	"os/exec"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/telemetry"
	"github.com/den-agent/harness/telemetry/telemetrytest"
)

// A turn is one trace with the caller's: the caller's span holds den's
// request, which holds the turn, which holds the tool calls, the sandbox,
// and each call to the caller's tools, whose handler's span is the child
// of den's. No span holds the instructions, a message, an input or an
// output.
func TestTrace(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	rec := telemetrytest.Record(t)
	m := &script{steps: []string{"$ shopnexus listOrders limit=7; shopnexus cancelOrder id=SN-1", "ok"}}
	hs, _ := setup(t, m)
	c := &client.Client{URL: hs.URL + "/invocations"}

	ctx, root := telemetry.Start(t.Context(), "caller")
	stream, err := c.Start(ctx, api.TurnRequest{ConversationID: "c", TurnID: "t", Instructions: "secret instructions", History: []agent.Message{agent.User("secret question")}},
		shopnexus().Only("listOrders", "cancelOrder"))
	if err != nil {
		t.Fatal(err)
	}
	for range stream.Events() {
	}
	if _, err := stream.Result(); err != nil {
		t.Fatal(err)
	}
	root.End()

	turn := telemetrytest.Find(t, rec, "invoke_agent")
	telemetrytest.ChildOf(t, turn, request(t, rec, "turn").SpanContext())
	telemetrytest.ChildOf(t, request(t, rec, "turn"), root.SpanContext())
	telemetrytest.ChildOf(t, telemetrytest.Find(t, rec, "execute_tool bash"), turn.SpanContext())
	telemetrytest.ChildOf(t, telemetrytest.Find(t, rec, "start sandbox"), turn.SpanContext())

	list := telemetrytest.Find(t, rec, "call shopnexus listOrders")
	telemetrytest.ChildOf(t, list, turn.SpanContext())
	telemetrytest.ChildOf(t, telemetrytest.Find(t, rec, "execute_tool listOrders"), list.SpanContext())
	cancel := telemetrytest.Find(t, rec, "call shopnexus cancelOrder")
	if cancel.Status().Code != codes.Error || cancel.Status().Description != "the tool returned an error" {
		t.Errorf("cancelOrder's status %+v", cancel.Status())
	}
	telemetrytest.ChildOf(t, request(t, rec, "call_result"), root.SpanContext())

	for _, s := range rec.Ended() {
		if s.SpanContext().TraceID() != root.SpanContext().TraceID() {
			t.Errorf("span %q is in another trace", s.Name())
		}
		for _, a := range s.Attributes() {
			if v := a.Value.String(); strings.Contains(v, "secret") || strings.Contains(v, "SN-1") || strings.Contains(v, "limit") {
				t.Errorf("span %q holds content in %s: %s", s.Name(), a.Key, v)
			}
		}
		for _, e := range s.Events() {
			for _, a := range e.Attributes {
				if strings.Contains(a.Value.String(), "SN-1") {
					t.Errorf("span %q's event %q holds the tool's output", s.Name(), e.Name)
				}
			}
		}
	}
}

// request returns the span of a POST /invocations that carried kind.
func request(t *testing.T, rec *tracetest.SpanRecorder, kind string) sdktrace.ReadOnlySpan {
	t.Helper()
	for _, s := range rec.Ended() {
		if s.Name() != "POST /invocations" {
			continue
		}
		for _, a := range s.Attributes() {
			if a.Key == telemetry.Invocation && a.Value.AsString() == kind {
				return s
			}
		}
	}
	t.Fatalf("no POST /invocations with a %s", kind)
	return nil
}
