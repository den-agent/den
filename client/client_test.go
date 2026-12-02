package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/den-agent/harness/api"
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

func TestStream(t *testing.T) {
	calls := make(chan Call, 1)
	hs, got, sent := runtime(t,
		api.Call{ID: "call-1", Source: "shop", Tool: "getOrder", Input: json.RawMessage(`{"id":"SN-1"}`)},
		api.Call{ID: "call-2", Source: "shop", Tool: "cancelOrder", Input: json.RawMessage(`{"id":"SN-2"}`)},
		api.Call{ID: "call-3", Source: "shop", Tool: "boom", Input: json.RawMessage(`{}`)},
		api.Call{ID: "call-4", Source: "shop", Tool: "nope", Input: json.RawMessage(`{}`)},
		api.Call{ID: "call-5", Source: "shop", Tool: "refund", Input: json.RawMessage(`{"id":"SN-3"}`)},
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
	if len(sent.Sources) != 1 || sent.Sources[0].Name != "shop" || len(sent.Sources[0].Tools) != 4 {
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
	} {
		if g := got[id]; g.TurnID != want.TurnID || g.ConversationID != "c" || "c/"+g.CallID != id || string(g.Output) != string(want.Output) || g.Error != want.Error ||
			g.Pending != want.Pending || fmt.Sprint(g.Declined) != fmt.Sprint(want.Declined) {
			t.Errorf("%s: %+v, want %+v", id, g, want)
		}
	}
}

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

// A turn naming a skill the runtime lacks is refused with its digest;
// Start uploads the bundle, in the same session, and sends the turn
// again.
func TestSkillUpload(t *testing.T) {
	var mu sync.Mutex
	have := map[string]string{}
	digests := map[string]string{"pdf bundle": "sha256:aa", "csv bundle": "sha256:bb"}
	turns := 0
	mux := http.NewServeMux()
	mux.HandleFunc("POST /invocations", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Content-Type") == "application/zstd" {
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get(api.SessionHeader) != "c" {
				fmt.Fprint(w, `{"error":"another session","code":"bad_request"}`)
				return
			}
			have[digests[string(body)]] = string(body)
			_ = json.NewEncoder(w).Encode(api.Added{Digest: digests[string(body)]})
			return
		}
		var inv api.Invocation
		_ = json.NewDecoder(r.Body).Decode(&inv)
		req := inv.Turn
		turns++
		var missing []string
		for _, s := range req.Skills {
			if _, ok := have[s.Digest]; !ok {
				missing = append(missing, s.Digest)
			}
		}
		if len(missing) > 0 {
			_ = json.NewEncoder(w).Encode(api.Error{Error: "upload", Code: api.CodeMissingSkills, MissingSkills: missing})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		data, _ := json.Marshal(api.TurnResult{Stop: "done"})
		fmt.Fprintf(w, "event: result\ndata: %s\n\n", data)
	})
	hs := httptest.NewServer(mux)
	t.Cleanup(hs.Close)
	req := api.TurnRequest{ConversationID: "c", Skills: []api.Skill{{Name: "pdf", Digest: "sha256:aa"}, {Name: "csv", Digest: "sha256:bb"}}}

	_, err := (&Client{URL: hs.URL + "/invocations"}).Start(t.Context(), req)
	if r, ok := errors.AsType[*RefusalError](err); !ok || r.Code != api.CodeMissingSkills || len(r.MissingSkills) != 2 {
		t.Fatalf("no Bundle: %v", err)
	}
	have["sha256:aa"] = "pdf"
	c := &Client{URL: hs.URL + "/invocations", Bundle: func(_ context.Context, s api.Skill) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(s.Name + " bundle")), nil
	}}
	turns = 0
	stream, err := c.Start(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	for range stream.Events() {
	}
	if res, err := stream.Result(); err != nil || res.Stop != "done" || turns != 2 || have["sha256:bb"] != "csv bundle" || have["sha256:aa"] != "pdf" {
		t.Fatalf("result %+v %v; turns %d; have %v", res, err, turns, have)
	}
	// A bundle whose digest is not the one asked for fails.
	if err := c.PutSkill(t.Context(), "c", "sha256:cc", strings.NewReader("csv bundle")); err == nil || !strings.Contains(err.Error(), "not sha256:cc") {
		t.Fatalf("wrong bundle: %v", err)
	}
}

// NewMemory sends no spec, sets the turn's memory_tool, and runs the
// memory tool's calls with the update it was given.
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
