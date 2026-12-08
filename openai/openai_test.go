package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/telemetry/telemetrytest"
)

func sse(chunks ...string) string {
	var b strings.Builder
	for _, c := range chunks {
		fmt.Fprintf(&b, "data: %s\n\n", c)
	}
	return b.String()
}

// F-MODEL-01 1, 3, 4, 5, 6, A2.
func TestStream(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("request %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &body)
		io.WriteString(w, ": keepalive\n\n"+sse(
			`{"choices":[{"delta":{"reasoning_content":"think"}}]}`,
			`{"choices":[{"delta":{"content":"Look"}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"read","arguments":"{\"pa"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"th\":\"x\"}"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"c2","function":{"name":"bash","arguments":"{}"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":80,"cache_write_tokens":15},"completion_tokens_details":{"reasoning_tokens":5}}}`,
			`[DONE]`))
	}))
	defer srv.Close()

	m := &Model{BaseURL: srv.URL + "/v1/", APIKey: "k", Model: "m", Extra: map[string]any{"temperature": 0.5}}
	var deltas []string
	resp, err := m.Stream(context.Background(), agent.Request{
		System: "sys",
		Messages: []agent.Message{
			agent.User("hi"),
			{Role: agent.RoleAssistant, Reasoning: "r", ToolCalls: []agent.ToolCall{{ID: "a", Name: "read", Input: ""}}},
			{Role: agent.RoleTool, ToolCallID: "a", Content: "denied", IsError: true},
		},
		Tools: []agent.ToolSpec{{Name: "read", Description: "Read.", Schema: []byte(`{"type":"object"}`)}},
	}, func(d agent.Delta) { deltas = append(deltas, d.Reasoning+"|"+d.Text) })
	if err != nil {
		t.Fatal(err)
	}
	msg, usage := resp.Message, resp.Usage
	if msg.Content != "Look" || msg.Reasoning != "think" || len(msg.ToolCalls) != 2 ||
		msg.ToolCalls[0] != (agent.ToolCall{ID: "c1", Name: "read", Input: `{"path":"x"}`}) ||
		msg.ToolCalls[1] != (agent.ToolCall{ID: "c2", Name: "bash", Input: "{}"}) {
		t.Fatalf("message: %+v", msg)
	}
	if strings.Join(deltas, " ") != "think| |Look" {
		t.Fatalf("deltas: %v", deltas)
	}
	if usage != (agent.Usage{InputTokens: 100, OutputTokens: 20, CachedTokens: 80, CacheWriteTokens: 15, ReasoningTokens: 5}) {
		t.Fatalf("usage: %+v", usage)
	}

	got, _ := json.Marshal(body["messages"])
	want := `[{"content":"sys","role":"system"},{"content":"hi","role":"user"},` +
		`{"content":null,"reasoning_content":"r","role":"assistant","tool_calls":[{"function":{"arguments":"{}","name":"read"},"id":"a","type":"function"}]},` +
		`{"content":"error: denied","role":"tool","tool_call_id":"a"}]`
	if string(got) != want {
		t.Fatalf("messages:\n%s\nwant\n%s", got, want)
	}
	if body["temperature"] != 0.5 || body["tool_choice"] != nil || body["stream"] != any(true) || len(body["tools"].([]any)) != 1 || body["reasoning_effort"] != nil {
		t.Fatalf("body: %v", body)
	}
}

// A request's effort goes as reasoning_effort, which the model's Extra
// may still set for every request instead.
// F-MODEL-01 2. R-MODEL-04.
func TestEffort(t *testing.T) {
	var got []any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &body)
		got = append(got, body["reasoning_effort"])
		io.WriteString(w, sse(`{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, `[DONE]`))
	}))
	defer srv.Close()
	req := agent.Request{System: "sys", Messages: []agent.Message{agent.User("hi")}, Effort: "low"}
	for _, m := range []*Model{
		{BaseURL: srv.URL, Model: "m"},
		{BaseURL: srv.URL, Model: "m", Extra: map[string]any{"reasoning_effort": "max"}},
	} {
		if _, err := m.Stream(t.Context(), req, nil); err != nil {
			t.Fatal(err)
		}
	}
	if fmt.Sprint(got) != "[low max]" {
		t.Fatalf("reasoning_effort %v, want [low max]", got)
	}
}

// F-MODEL-01 A3, A5, E1, E2, E3, E5.
// A request's temperature and output limit go as temperature and
// max_tokens, which the model's Extra may still set for every request
// instead; none sends neither.
func TestTemperatureAndMaxTokens(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &body)
		got = append(got, fmt.Sprint(body["temperature"], " ", body["max_tokens"]))
		io.WriteString(w, sse(`{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, `[DONE]`))
	}))
	defer srv.Close()
	zero := 0.0
	for _, c := range []struct {
		req agent.Request
		m   *Model
	}{
		{agent.Request{Temperature: &zero, MaxOutputTokens: 900}, &Model{BaseURL: srv.URL, Model: "m"}},
		{agent.Request{Temperature: &zero, MaxOutputTokens: 900}, &Model{BaseURL: srv.URL, Model: "m", Extra: map[string]any{"max_tokens": 50}}},
		{agent.Request{}, &Model{BaseURL: srv.URL, Model: "m"}},
	} {
		c.req.System, c.req.Messages = "sys", []agent.Message{agent.User("hi")}
		if _, err := c.m.Stream(t.Context(), c.req, nil); err != nil {
			t.Fatal(err)
		}
	}
	if want := "[0 900 0 50 <nil> <nil>]"; fmt.Sprint(got) != want {
		t.Fatalf("temperature and max_tokens %v, want %s", got, want)
	}
}

// A 429 that asks for longer than the quick tries is handed to the loop
// at once as agent.RateLimitError, with the wait; one that does not say is
// tried again, then handed over with no wait.
// F-MODEL-01 E6.
func TestRateLimitError(t *testing.T) {
	for header, want := range map[string]struct {
		calls int32
		after time.Duration
	}{"30": {1, 30 * time.Second}, "": {attempts, 0}} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			if header != "" {
				w.Header().Set("Retry-After", header)
			}
			http.Error(w, `{"error":"rate limit"}`, http.StatusTooManyRequests)
		}))
		m := &Model{BaseURL: srv.URL, Model: "m"}
		_, err := m.Stream(t.Context(), agent.Request{System: "sys", Messages: []agent.Message{agent.User("hi")}}, nil)
		srv.Close()
		var rl *agent.RateLimitError
		if !errors.As(err, &rl) || rl.RetryAfter != want.after || calls.Load() != want.calls {
			t.Errorf("Retry-After %q: err %v, %d calls", header, err, calls.Load())
		}
	}
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	for v, want := range map[string]time.Duration{
		"12": 12 * time.Second, "0.5": 500 * time.Millisecond, "-1": 0, "soon": 0,
		"Tue, 08 Dec 2026 10:00:45 GMT": 45 * time.Second, "Tue, 08 Dec 2026 09:00:00 GMT": 0,
	} {
		if got := retryAfter(v, now); got != want {
			t.Errorf("retryAfter(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestRetryAndErrors(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch n := calls.Add(1); {
		case r.URL.Path == "/full/chat/completions":
			http.Error(w, `{"error":{"message":"This model's maximum context length is 128000 tokens","code":"context_length_exceeded"}}`, http.StatusBadRequest)
		case r.URL.Path == "/spent/chat/completions":
			http.Error(w, `{"error":{"type":"budget_exceeded","message":"budget exceeded"}}`, http.StatusPaymentRequired)
		case r.URL.Path == "/bad/chat/completions":
			http.Error(w, `{"error":"bad model"}`, http.StatusBadRequest)
		case r.URL.Path == "/long/chat/completions":
			io.WriteString(w, sse(`{"choices":[{"delta":{"content":"half"},"finish_reason":"length"}]}`, `[DONE]`))
		case r.URL.Path == "/longcall/chat/completions":
			io.WriteString(w, sse(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"write","arguments":"{\"content\": \"aaa"}}]},"finish_reason":"length"}]}`, `[DONE]`))
		case r.URL.Path == "/cut/chat/completions":
			io.WriteString(w, sse(`{"choices":[{"delta":{"content":"par"}}]}`))
		case r.URL.Path == "/badchunk/chat/completions":
			io.WriteString(w, sse(`{"choices":[`))
		case r.URL.Path == "/errchunk/chat/completions":
			io.WriteString(w, sse(`{"error":{"message":"overloaded"}}`))
		case n == 1:
			http.Error(w, "busy", http.StatusServiceUnavailable)
		default:
			io.WriteString(w, sse(`{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, `[DONE]`))
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	req := agent.Request{Messages: []agent.Message{agent.User("hi")}}
	noop := func(agent.Delta) {}

	resp, err := (&Model{BaseURL: srv.URL}).Stream(ctx, req, noop)
	if err != nil || resp.Message.Content != "ok" || resp.Truncated || calls.Load() != 2 {
		t.Fatalf("retry: %v %+v after %d calls", err, resp, calls.Load())
	}
	if resp, err := (&Model{BaseURL: srv.URL + "/long"}).Stream(ctx, req, noop); err != nil || !resp.Truncated || resp.Message.Content != "half" {
		t.Fatalf("length: %v %+v", err, resp)
	}
	// A tool call the limit cut comes back as it is, for the loop to handle.
	if resp, err := (&Model{BaseURL: srv.URL + "/longcall"}).Stream(ctx, req, noop); err != nil || !resp.Truncated || len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].Input != `{"content": "aaa` {
		t.Fatalf("length in a call: %v %+v", err, resp)
	}
	if _, err := (&Model{BaseURL: srv.URL + "/bad"}).Stream(ctx, req, noop); err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("400: %v", err)
	}
	if _, err := (&Model{BaseURL: srv.URL + "/bad"}).Stream(ctx, req, noop); errors.Is(err, agent.ErrContextFull) {
		t.Fatalf("400 read as a full context: %v", err)
	}
	if _, err := (&Model{BaseURL: srv.URL + "/full"}).Stream(ctx, req, noop); !errors.Is(err, agent.ErrContextFull) {
		t.Fatalf("full context: %v", err)
	}
	if _, err := (&Model{BaseURL: srv.URL + "/spent"}).Stream(ctx, req, noop); !errors.Is(err, agent.ErrBudgetSpent) {
		t.Fatalf("spent budget: %v", err)
	}
	if _, err := (&Model{BaseURL: srv.URL + "/cut"}).Stream(ctx, req, noop); err == nil || !strings.Contains(err.Error(), "ended before") {
		t.Fatalf("cut stream: %v", err)
	}
	if _, err := (&Model{BaseURL: srv.URL + "/badchunk"}).Stream(ctx, req, noop); err == nil || !strings.Contains(err.Error(), "bad stream chunk") {
		t.Fatalf("bad chunk: %v", err)
	}
	if _, err := (&Model{BaseURL: srv.URL + "/errchunk"}).Stream(ctx, req, noop); err == nil || !strings.Contains(err.Error(), "overloaded") {
		t.Fatalf("error chunk: %v", err)
	}
}

// A context that ends while a retry waits ends the call with its error.
// F-MODEL-01 E4.
func TestRetryContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		cancel()
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	_, err := (&Model{BaseURL: srv.URL}).Stream(ctx, agent.Request{Messages: []agent.Message{agent.User("hi")}}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want the context's", err)
	}
}

// A fragment with no index goes on the last call, unless it has an id;
// a call with no id gets one.
// F-MODEL-01 A4, A6.
func TestToolCallFragments(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, sse(
			`{"choices":[{"delta":{"tool_calls":[{"id":"a","function":{"name":"read","arguments":"{\"pa"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"function":{"arguments":"th\":1}"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":5,"function":{"name":"bash","arguments":"{}"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
			`[DONE]`))
	}))
	defer srv.Close()
	resp, err := (&Model{BaseURL: srv.URL}).Stream(t.Context(), agent.Request{Messages: []agent.Message{agent.User("hi")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := resp.Message.ToolCalls
	if len(calls) != 2 || calls[0] != (agent.ToolCall{ID: "a", Name: "read", Input: `{"path":1}`}) || calls[1].Name != "bash" || calls[1].ID == "" {
		t.Fatalf("calls %+v", calls)
	}
}

// A model call is one span with its usage and finish reason, and its
// request carries the trace to the gateway. The key and the messages stay
// out of the trace.
// F-MODEL-01 6.
func TestStreamSpan(t *testing.T) {
	rec := telemetrytest.Record(t)
	var traceparent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceparent = r.Header.Get("Traceparent")
		io.WriteString(w, sse(
			`{"choices":[{"delta":{"content":"hello"},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,"cache_creation_input_tokens":12,"prompt_tokens_details":{"cached_tokens":80}}}`,
			`[DONE]`))
	}))
	defer srv.Close()
	m := &Model{BaseURL: srv.URL + "/v1", APIKey: "sk-secret", Model: "m"}
	if _, err := m.Stream(t.Context(), agent.Request{System: "sys", Messages: []agent.Message{agent.User("my secret question")}, Effort: "high"}, nil); err != nil {
		t.Fatal(err)
	}
	span := telemetrytest.Find(t, rec, "chat m")
	want := map[attribute.Key]string{
		"gen_ai.operation.name": "chat", "gen_ai.request.model": "m", "server.address": "127.0.0.1",
		"gen_ai.usage.input_tokens": "100", "gen_ai.usage.cache_read.input_tokens": "80", "gen_ai.usage.cache_creation.input_tokens": "12", "gen_ai.usage.output_tokens": "20",
		"gen_ai.response.finish_reasons": `["stop"]`, "den.model.effort": "high",
	}
	for _, a := range span.Attributes() {
		if v, ok := want[a.Key]; ok && a.Value.String() != v {
			t.Errorf("%s = %s, want %s", a.Key, a.Value.String(), v)
		}
		delete(want, a.Key)
		if strings.Contains(a.Value.String(), "secret") {
			t.Errorf("%s holds the key or a message", a.Key)
		}
	}
	if len(want) > 0 {
		t.Errorf("missing %v", want)
	}
	if len(span.Events()) != 1 || span.Events()[0].Name != "first token" {
		t.Errorf("events %v", span.Events())
	}
	req := telemetrytest.Find(t, rec, "POST "+strings.TrimPrefix(srv.URL, "http://"))
	telemetrytest.ChildOf(t, req, span.SpanContext())
	if !strings.Contains(traceparent, req.SpanContext().SpanID().String()) {
		t.Errorf("traceparent %q, want the request's span", traceparent)
	}
}

// A tool's images go after the step's last result, in a user message: a
// tool message holds text only, and nothing may come between a step's
// results. A user's images go in its own message.
// F-MODEL-01 A1. R-MODEL-02.
func TestImages(t *testing.T) {
	png := agent.Image{Path: "/workspace/a.png", MediaType: "image/png", Data: []byte{1, 2}}
	req := agent.Request{System: "s", Messages: []agent.Message{
		{Role: agent.RoleUser, Content: "what is this?", Images: []agent.Image{png}},
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "a", Name: "view", Input: "{}"}, {ID: "b", Name: "bash", Input: "{}"}}},
		{Role: agent.RoleTool, ToolCallID: "a", Content: "[viewed]", Images: []agent.Image{png}},
		{Role: agent.RoleTool, ToolCallID: "b", Content: "ok"},
		{Role: agent.RoleAssistant, Content: "a cat"},
	}}
	data, err := json.Marshal(wireMessages(req))
	if err != nil {
		t.Fatal(err)
	}
	const url = `{"type":"image_url","image_url":{"url":"data:image/png;base64,AQI="}}`
	want := `[{"role":"system","content":"s"},` +
		`{"role":"user","content":[{"type":"text","text":"what is this?"},` + url + `]},` +
		`{"role":"assistant","content":null,"tool_calls":[{"id":"a","type":"function","function":{"name":"view","arguments":"{}"}},{"id":"b","type":"function","function":{"name":"bash","arguments":"{}"}}]},` +
		`{"role":"tool","content":"[viewed]","tool_call_id":"a"},` +
		`{"role":"tool","content":"ok","tool_call_id":"b"},` +
		`{"role":"user","content":[{"type":"text","text":"[the images of tool call a]"},` + url + `]},` +
		`{"role":"assistant","content":"a cat"}]`
	if string(data) != want {
		t.Errorf("got  %s\nwant %s", data, want)
	}
}
