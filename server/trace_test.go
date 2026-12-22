package server

import (
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/skills"
	"github.com/den-agent/den/telemetry"
	"github.com/den-agent/den/telemetry/telemetrytest"
)

// A turn is one trace with the caller's: the caller's span holds den's
// request, which holds the turn, which holds the tool calls, the sandbox,
// and each call to the caller's tools, whose handler's span is the child
// of den's. No span holds the instructions, a message, an input or an
// output.
// F-CALL-02 6.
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

// A skill's load is a span in the tool call that loads it, which holds
// the call that asks the caller for the bundle's URL, with the caller's
// handler under it, and the fetch. No span holds the URL's query.
func TestSkillTrace(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	rec := telemetrytest.Record(t)
	report, bundle := skillBundle(t, "report", "---\nname: report\ndescription: Monthly reports.\n---\nRun it.\n", map[string]string{})
	b := newBucket(t, bundle)
	m := &script{steps: []string{"skill report", "ok"}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Cache: t.TempDir(), Origins: []string{b.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()

	ctx, root := telemetry.Start(t.Context(), "caller")
	stream, err := (&client.Client{URL: hs.URL + "/invocations"}).Start(ctx,
		api.TurnRequest{ConversationID: "c", TurnID: "t", Instructions: "x", History: []agent.Message{agent.User("go")}, Skills: []api.Skill{report}},
		b.urls(map[string]int{}))
	if err != nil {
		t.Fatal(err)
	}
	for range stream.Events() {
	}
	if res, err := stream.Result(); err != nil || res.Error != "" || len(res.SkillErrors) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	root.End()

	load := telemetrytest.Find(t, rec, "load skill")
	telemetrytest.ChildOf(t, load, telemetrytest.Find(t, rec, "execute_tool skill").SpanContext())
	ask := telemetrytest.Find(t, rec, "call skills url")
	telemetrytest.ChildOf(t, ask, load.SpanContext())
	telemetrytest.ChildOf(t, telemetrytest.Find(t, rec, "execute_tool url"), ask.SpanContext())
	telemetrytest.ChildOf(t, telemetrytest.Find(t, rec, "fetch skill"), load.SpanContext())
	for _, s := range rec.Ended() {
		for _, a := range s.Attributes() {
			if strings.Contains(a.Value.String(), "secret") {
				t.Errorf("span %q holds the URL's query in %s", s.Name(), a.Key)
			}
		}
	}
}
