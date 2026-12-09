package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/den-agent/den/api"
)

type orderIn struct {
	ID string `json:"id" jsonschema:"The order's ID"`
}

type order struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func shop(calls chan<- Call) *Source {
	return NewSource("shop",
		NewTool("getOrder", "One order.", func(ctx context.Context, in orderIn) (order, error) {
			calls <- CallOf(ctx)
			return order{ID: in.ID, Status: "paid"}, nil
		}),
		NewTool("cancelOrder", "Cancel an order.", func(_ context.Context, in orderIn) (struct{}, error) {
			return struct{}{}, fmt.Errorf("order %s has shipped", in.ID)
		}),
		NewTool("refund", "Refund an order, once a person approves.", func(context.Context, orderIn) (struct{}, error) {
			return struct{}{}, Declined("not this customer")
		}),
		NewTool("boom", "Panic.", func(context.Context, struct{}) (struct{}, error) { panic("oops") }),
		NewTool("close", "Close a shop, once a person approves.", func(context.Context, orderIn) (struct{}, error) {
			return struct{}{}, fmt.Errorf("close: %w", Awaiting(json.RawMessage(`{"request_id":"A-1"}`)))
		}),
	)
}

// runtime is a fake den runtime. Its turn sends the given calls, then a
// result once every call has its result, which it records.
func runtime(t *testing.T, calls ...api.Call) (*httptest.Server, map[string]api.CallResult, *api.TurnRequest) {
	t.Helper()
	got := map[string]api.CallResult{}
	var mu sync.Mutex
	var req api.TurnRequest
	done := make(chan struct{}, len(calls))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /invocations", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(api.SessionHeader) == "" {
			http.Error(w, `{"error":"no session"}`, http.StatusUnauthorized)
			return
		}
		var inv api.Invocation
		_ = json.NewDecoder(r.Body).Decode(&inv)
		switch {
		case inv.CallResult != nil:
			mu.Lock()
			got[r.Header.Get(api.SessionHeader)+"/"+inv.CallResult.CallID] = *inv.CallResult
			mu.Unlock()
			fmt.Fprint(w, "{}")
			done <- struct{}{}
			return
		case inv.Control != nil:
			fmt.Fprint(w, `{"error":"no such turn is running","code":"no_turn"}`)
			return
		}
		req = *inv.Turn
		if req.ConversationID == "busy" {
			fmt.Fprint(w, `{"error":"a turn is running","code":"busy"}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(name string, v any) {
			data, _ := json.Marshal(v)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data)
			w.(http.Flusher).Flush()
		}
		fmt.Fprint(w, ": keepalive\n\n")
		send("text", map[string]string{"type": "text", "delta": "hi"})
		for _, c := range calls {
			send(api.EventCall, c)
		}
		for range calls {
			<-done
		}
		send(api.EventResult, api.TurnResult{Stop: "done"})
	})
	hs := httptest.NewServer(mux)
	t.Cleanup(hs.Close)
	return hs, got, &req
}

// F-CLIENT-01. F-CLIENT-02. F-CLIENT-03 A1, A2, A3, A4, E1.
func TestStream(t *testing.T) {
	calls := make(chan Call, 1)
	hs, got, sent := runtime(t,
		api.Call{ID: "call-1", Source: "shop", Tool: "getOrder", Input: json.RawMessage(`{"id":"SN-1"}`)},
		api.Call{ID: "call-2", Source: "shop", Tool: "cancelOrder", Input: json.RawMessage(`{"id":"SN-2"}`)},
		api.Call{ID: "call-3", Source: "shop", Tool: "boom", Input: json.RawMessage(`{}`)},
		api.Call{ID: "call-4", Source: "shop", Tool: "nope", Input: json.RawMessage(`{}`)},
		api.Call{ID: "call-5", Source: "shop", Tool: "refund", Input: json.RawMessage(`{"id":"SN-3"}`)},
		api.Call{ID: "call-6", Source: "shop", Tool: "close", Input: json.RawMessage(`{"id":"S-1"}`)},
	)
	c := &Client{URL: hs.URL + "/invocations"}
	stream, err := c.Start(t.Context(), api.TurnRequest{ConversationID: "c", TurnID: "t"}, shop(calls), NewSource("empty"))
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for e := range stream.Events() {
		texts = append(texts, e.Type+":"+e.Delta)
	}
	res, err := stream.Result()
	if err != nil || res.Stop != "done" || strings.Join(texts, ",") != "text:hi" {
		t.Fatalf("result %+v, %v; events %v", res, err, texts)
	}
	if len(sent.Sources) != 1 || sent.Sources[0].Name != "shop" || len(sent.Sources[0].Tools) != 5 {
		t.Fatalf("sources %+v", sent.Sources)
	}
	if call := <-calls; call != (Call{ConversationID: "c", TurnID: "t", ID: "call-1", Source: "shop", Tool: "getOrder"}) {
		t.Fatalf("call %+v", call)
	}
	for id, want := range map[string]api.CallResult{
		"c/call-1": {TurnID: "t", Output: json.RawMessage(`{"id":"SN-1","status":"paid"}`)},
		"c/call-2": {TurnID: "t", Error: "order SN-2 has shipped"},
		"c/call-3": {TurnID: "t", Error: "panic: oops"},
		"c/call-4": {TurnID: "t", Error: "shop has no tool nope"},
		"c/call-5": {TurnID: "t", Declined: &api.Declined{Reason: "not this customer"}},
		"c/call-6": {TurnID: "t", Awaiting: true, Output: json.RawMessage(`{"request_id":"A-1"}`)},
	} {
		if g := got[id]; g.TurnID != want.TurnID || g.ConversationID != "c" || "c/"+g.CallID != id || string(g.Output) != string(want.Output) || g.Error != want.Error ||
			g.Pending != want.Pending || g.Awaiting != want.Awaiting || fmt.Sprint(g.Declined) != fmt.Sprint(want.Declined) {
			t.Errorf("%s: %+v, want %+v", id, g, want)
		}
	}
}

// Run carries out a call outside a turn: the handler's result, and an
// error for a panic or a tool the source does not have.
func TestSourceRun(t *testing.T) {
	calls := make(chan Call, 1)
	s := shop(calls)
	res, err := s.Run(t.Context(), "getOrder", json.RawMessage(`{"id":"SN-1"}`))
	if err != nil || string(res.JSON) != `{"id":"SN-1","status":"paid"}` {
		t.Errorf("getOrder: %s, %v", res.JSON, err)
	}
	if call := <-calls; call != (Call{}) {
		t.Errorf("a call outside a turn: %+v", call)
	}
	if _, err := s.Run(t.Context(), "boom", json.RawMessage(`{}`)); err == nil || err.Error() != "panic: oops" {
		t.Errorf("boom: %v", err)
	}
	if _, err := s.Only("getOrder").Run(t.Context(), "refund", json.RawMessage(`{}`)); err == nil || err.Error() != "shop has no tool refund" {
		t.Errorf("a tool Only left out: %v", err)
	}
}

// F-CLIENT-01 E3, E4. F-CLIENT-04 E1.
func TestRefusals(t *testing.T) {
	hs, _, _ := runtime(t)
	if _, err := (&Client{URL: hs.URL + "/invocations"}).Start(t.Context(), api.TurnRequest{ConversationID: "busy"}); !errors.Is(err, ErrBusy) {
		t.Fatalf("busy: %v", err)
	}
	_, err := (&Client{URL: hs.URL + "/invocations"}).Start(t.Context(), api.TurnRequest{})
	if se, ok := errors.AsType[*StatusError](err); !ok || se.Code != http.StatusUnauthorized || se.Message != "no session" {
		t.Fatalf("not 200: %v", err)
	}
	if err := (&Client{URL: hs.URL + "/invocations"}).Stop(t.Context(), "c", "t"); !errors.Is(err, ErrNoTurn) {
		t.Fatalf("stop: %v", err)
	}
}

func TestNewTool(t *testing.T) {
	s := shop(nil)
	cancel, _ := s.find("cancelOrder")
	if cancel.Spec.OutputSchema != nil {
		t.Fatalf("cancelOrder %+v", cancel.Spec)
	}
	get, _ := s.find("getOrder")
	if in := string(get.Spec.InputSchema); in != `{"type":"object","properties":{"id":{"type":"string","description":"The order's ID"}},"required":["id"],"additionalProperties":false}` {
		t.Fatalf("input schema %s", in)
	}
	if out := string(get.Spec.OutputSchema); !strings.Contains(out, `"required":["id","status"]`) {
		t.Fatalf("output schema %s", out)
	}
	if only := s.Only("getOrder", "missing"); len(only.tools) != 1 || only.Name() != "shop" {
		t.Fatalf("only %+v", only)
	}
	res, err := run(t.Context(), []*Source{shop(nil)}, api.Call{Source: "shop", Tool: "cancelOrder", Input: json.RawMessage(`{"id":"x"}`)})
	if err == nil || res.Pending {
		t.Fatalf("cancel: %+v %v", res, err)
	}
}

// SkillURLs sends no source, and answers the runtime's call for a skill's
// bundle with the URL it gives. A turn with skills and no SkillURLs is not
// sent.
// F-CLIENT-01 E1.
func TestSkillURLs(t *testing.T) {
	ref := api.Skill{Name: "pdf", Digest: "sha256:aa", When: "Use for PDFs."}
	input, _ := json.Marshal(ref)
	hs, got, sent := runtime(t, api.Call{ID: "call-1", Source: api.SkillSource, Tool: api.SkillURLTool, Input: input})
	var asked api.Skill
	urls := SkillURLs(func(ctx context.Context, sk api.Skill) (string, error) {
		asked = sk
		if CallOf(ctx).ConversationID != "c" {
			return "", errors.New("no call")
		}
		return "https://bucket.example.com/aa?sig=x", nil
	})
	req := api.TurnRequest{ConversationID: "c", TurnID: "t", Skills: []api.Skill{ref}}
	c := &Client{URL: hs.URL + "/invocations"}
	if _, err := c.Start(t.Context(), req); err == nil || !strings.Contains(err.Error(), "SkillURLs") {
		t.Fatalf("no SkillURLs: %v", err)
	}
	stream, err := c.Start(t.Context(), req, urls)
	if err != nil {
		t.Fatal(err)
	}
	for range stream.Events() {
	}
	if len(sent.Sources) != 0 || sent.MemoryTool {
		t.Fatalf("sources %+v", sent.Sources)
	}
	if asked.Name != "pdf" || asked.When != ref.When || string(got["c/call-1"].Output) != `{"url":"https://bucket.example.com/aa?sig=x"}` {
		t.Fatalf("asked %+v, result %+v", asked, got["c/call-1"])
	}
}

// NewMemory sends no spec, sets the turn's memory_tool, and runs the
// memory tool's calls with the update it was given.
// F-CLIENT-01 1.
func TestMemory(t *testing.T) {
	hs, got, sent := runtime(t, api.Call{ID: "call-1", Source: api.MemorySource, Tool: api.MemoryTool, Input: json.RawMessage(`{"delete":["m2"],"add":["Wants amounts newest first."]}`)})
	var update api.MemoryUpdate
	mem := NewMemory(func(_ context.Context, u api.MemoryUpdate) (api.MemoryUpdated, error) {
		update = u
		return api.MemoryUpdated{Added: []string{"m7"}}, nil
	})
	c := &Client{URL: hs.URL + "/invocations"}
	stream, err := c.Start(t.Context(), api.TurnRequest{ConversationID: "c", TurnID: "t"}, mem)
	if err != nil {
		t.Fatal(err)
	}
	for range stream.Events() {
	}
	if !sent.MemoryTool || len(sent.Sources) != 0 {
		t.Fatalf("memory_tool %v, sources %+v", sent.MemoryTool, sent.Sources)
	}
	if fmt.Sprint(update) != "{[m2] [Wants amounts newest first.]}" || string(got["c/call-1"].Output) != `{"added":["m7"]}` {
		t.Fatalf("update %+v, result %+v", update, got["c/call-1"])
	}
}

// A memory handler that gives fewer ids than notes added fails the call.
func TestMemoryIDsCounted(t *testing.T) {
	hs, got, _ := runtime(t, api.Call{ID: "call-1", Source: api.MemorySource, Tool: api.MemoryTool, Input: json.RawMessage(`{"add":["a","b"]}`)})
	mem := NewMemory(func(context.Context, api.MemoryUpdate) (api.MemoryUpdated, error) {
		return api.MemoryUpdated{Added: []string{"m7"}}, nil
	})
	stream, err := (&Client{URL: hs.URL + "/invocations"}).Start(t.Context(), api.TurnRequest{ConversationID: "c", TurnID: "t"}, mem)
	if err != nil {
		t.Fatal(err)
	}
	for range stream.Events() {
	}
	if e := got["c/call-1"].Error; !strings.Contains(e, "1 ids for 2 added notes") {
		t.Fatalf("error %q", e)
	}
}

// A stream that ends without a result, or carries an event that does not
// decode, leaves Result with an error, and Result before Events has one
// too.
// F-CLIENT-02 E1, E3, E4, E5.
func TestStreamBroken(t *testing.T) {
	for name, body := range map[string]string{
		"no result":  "event: text\ndata: {\"type\":\"text\",\"delta\":\"hi\"}\n\n",
		"bad event":  "event: text\ndata: {\"type\":\n\n",
		"bad result": "event: result\ndata: [\n\n",
	} {
		hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, body)
		}))
		stream, err := (&Client{URL: hs.URL}).Start(t.Context(), api.TurnRequest{ConversationID: "c", TurnID: "t"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Result(); err == nil {
			t.Errorf("%s: a result before Events", name)
		}
		for range stream.Events() {
		}
		hs.Close()
		if res, err := stream.Result(); err == nil {
			t.Errorf("%s: result %+v and no error", name, res)
		}
	}
}

// A turn answered with a refusal other than busy, or with JSON that is
// not one, is not started, and neither is one whose request fails; a
// control refused for another reason than no_turn returns the refusal.
// F-CLIENT-01 E2, E5, E6. F-CLIENT-04 E2.
func TestStartRefused(t *testing.T) {
	answer := `{"error":"instructions are empty","code":"bad_request"}`
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, answer) }))
	c := &Client{URL: hs.URL}
	if _, err := c.Start(t.Context(), api.TurnRequest{ConversationID: "c"}); !isRefusal(err, api.CodeBadRequest) {
		t.Errorf("refused: %v", err)
	}
	if err := c.Pause(t.Context(), "c", "t"); !isRefusal(err, api.CodeBadRequest) {
		t.Errorf("control refused: %v", err)
	}
	answer = `{}`
	if _, err := c.Start(t.Context(), api.TurnRequest{ConversationID: "c"}); err == nil || !strings.Contains(err.Error(), "without a stream") {
		t.Errorf("no stream: %v", err)
	}
	hs.Close()
	if _, err := c.Start(t.Context(), api.TurnRequest{ConversationID: "c"}); err == nil {
		t.Error("started on a closed server")
	}
}

func isRefusal(err error, code string) bool {
	r, ok := errors.AsType[*RefusalError](err)
	return ok && r.Code == code
}

// A call event that does not decode is answered with an error when its id
// can be read, so its command does not wait for the turn's end; one whose
// id cannot be read ends the stream. F-CLIENT-02 A2, E6.
func TestCallUnread(t *testing.T) {
	for name, c := range map[string]struct {
		data   string
		answer bool
	}{
		"bad field": {`{"id":"call-9","source":"shop","tool":"getOrder","input":{},"agent":5}`, true},
		"no id":     {`{"source":["shop"]}`, false},
	} {
		posted := make(chan api.CallResult, 1)
		hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var inv api.Invocation
			_ = json.NewDecoder(r.Body).Decode(&inv)
			if inv.CallResult != nil {
				posted <- *inv.CallResult
				fmt.Fprint(w, "{}")
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", api.EventCall, c.data)
			w.(http.Flusher).Flush()
			if c.answer {
				select {
				case <-posted:
				case <-time.After(5 * time.Second):
					return // the call was never answered: no result
				}
			}
			fmt.Fprintf(w, "event: %s\ndata: {\"stop\":\"done\"}\n\n", api.EventResult)
		}))
		stream, err := (&Client{URL: hs.URL}).Start(t.Context(), api.TurnRequest{ConversationID: "c", TurnID: "t"}, shop(make(chan Call, 1)))
		if err != nil {
			t.Fatal(err)
		}
		for range stream.Events() {
		}
		res, err := stream.Result()
		switch {
		case c.answer && (err != nil || res.Stop != "done"):
			t.Errorf("%s: the call was not answered: %+v, %v", name, res, err)
		case !c.answer && err == nil:
			t.Errorf("%s: the stream went on: %+v", name, res)
		default:
		}
		hs.Close()
	}
}
