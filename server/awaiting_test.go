package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/source"
)

// held is a tool whose handler holds the call, as one that asks a person
// does, until release is closed or the turn ends.
func held(release <-chan struct{}) *client.Source {
	return client.NewSource("shop", client.Tool{
		Spec: source.Tool{Name: "refund", Summary: "Refund an order.", InputSchema: json.RawMessage(`{"type":"object"}`)},
		Run: func(ctx context.Context, _ json.RawMessage) (client.Result, error) {
			select {
			case <-release:
				return client.Result{JSON: json.RawMessage(`{"refund_id":"R-1"}`)}, nil
			case <-ctx.Done():
				return client.Result{}, ctx.Err()
			}
		},
	})
}

// A pause does not wait for a call held for a person: the call ends at
// once, as one that may or may not have been done.
// F-CALL-02 E8.
func TestPauseWithHeldCall(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ shop refund", "Answered.", "Again."}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	c := &client.Client{URL: hs.URL + "/invocations"}
	go func() {
		time.Sleep(500 * time.Millisecond)
		_ = c.Pause(context.Background(), "c", "t")
	}()
	began := time.Now()
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", TurnID: "t", Instructions: "x", History: []agent.Message{agent.User("go")}}, held(nil))
	took := time.Since(began)
	results := toolResults(res.Messages)
	if res.Stop != agent.StopPaused || took > 10*time.Second || len(results) != 1 ||
		results[0] != "shop refund has no result: the turn was paused before it came, so it may or may not have been done\n[exit code 1]" {
		t.Fatalf("took %s, stop %q, results %q", took, res.Stop, results)
	}
}

// awaited is a tool whose handler answers that a person must decide.
func awaited() *client.Source {
	return client.NewSource("shop", client.Tool{
		Spec: source.Tool{Name: "refund", Summary: "Refund an order.", InputSchema: json.RawMessage(`{"type":"object"}`)},
		Run: func(context.Context, json.RawMessage) (client.Result, error) {
			return client.Result{Awaiting: true, JSON: json.RawMessage(`{"request_id":"A-1"}`)}, nil
		},
	})
}

// A call that waits for a person ends its command with an error and
// nothing on stdout, so a pipe gets no placeholder, and the turn does not
// wait for the decision.
// F-CALL-02 E11.
func TestAwaiting(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ shop refund id=SN-7 | wc -c", "It waits for approval."}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("refund SN-7")}}, awaited())
	want := "shop refund is waiting for a person to approve it, so it has not run. Do not run it again or do the same another way; their decision will come to you as a message. Tell the user it is waiting for approval.\n" +
		`{"request_id":"A-1"}` + "\n0\n[exit code 1]"
	if got := toolResults(res.Messages); res.Stop != agent.StopDone || len(got) != 1 || got[0] != want {
		t.Fatalf("stop %q, results %q", res.Stop, got)
	}
}

// A turn may start from decisions on calls that waited: the history ends
// with the answer, and the model reads one notice with each decision.
// F-TURN-01 A1. F-CALL-07 2, 4, A3.
func TestDecisions(t *testing.T) {
	m := &script{steps: []string{"Refunded."}}
	hs, _ := setup(t, m)
	at := time.Date(2026, 12, 5, 9, 12, 0, 0, time.FixedZone("", 7*3600))
	history := []agent.Message{agent.User("refund SN-7 and SN-8"), {Role: agent.RoleAssistant, Content: "Both wait for approval."}}
	decisions := []api.Decision{
		{Call: api.Call{ID: "call-1", Source: "shop", Tool: "refund", Input: json.RawMessage(`{"id": "SN-7"}`)}, At: at, Output: json.RawMessage(`{"refund_id":"R-552"}`)},
		{Call: api.Call{ID: "call-2", Source: "shop", Tool: "refund", Input: json.RawMessage(`{"id":"SN-8"}`)}, Declined: &api.Declined{Reason: "over the limit"}},
	}
	_, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: history, Decisions: decisions})
	var res api.TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)
	want := `[shop refund {"id":"SN-7"}, which was waiting for a person, was approved at 2026-12-05 09:12 +07:00 and has run]` + "\n" + `{"refund_id":"R-552"}` +
		"\n\n" + `[shop refund {"id":"SN-8"}, which was waiting for a person, was declined, so it did not run.]` + "\nTheir reason: \"over the limit\".\nDo not run it again or do the same another way; tell the user it was declined."
	if n := notices(res.Messages); res.Stop != agent.StopDone || len(n) != 1 || n[0] != want {
		t.Fatalf("stop %q, error %q, notices:\n%s", res.Stop, res.Error, strings.Join(n, "\n---\n"))
	}
	if last := m.reqs[0].Messages[len(m.reqs[0].Messages)-1]; last.Content != want {
		t.Fatalf("the model's request ends with %q", last.Content)
	}
}

// Decisions are refused when malformed, and so is a turn whose history
// ends with tool calls that want their results.
// F-CALL-07 E1, E4.
func TestDecisionsRefused(t *testing.T) {
	hs, _ := setup(t, &script{})
	ok := api.Decision{Call: api.Call{Source: "shop", Tool: "refund"}}
	answered := []agent.Message{agent.User("go"), {Role: agent.RoleAssistant, Content: "Waiting."}}
	for name, req := range map[string]api.TurnRequest{
		"no tool":                  {History: answered, Decisions: []api.Decision{{Call: api.Call{Source: "shop"}}}},
		"two outcomes":             {History: answered, Decisions: []api.Decision{{Call: ok.Call, Error: "x", Declined: &api.Declined{}}}},
		"output and error":         {History: answered, Decisions: []api.Decision{{Call: ok.Call, Error: "x", Output: json.RawMessage(`{}`)}}},
		"tool calls last":          {History: []agent.Message{agent.User("go"), {Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "a", Name: "bash", Input: "{}"}}}}, Decisions: []api.Decision{ok}},
		"answer without decisions": {History: answered},
		"compact":                  {History: answered, Decisions: []api.Decision{ok}, Compact: &api.Compact{}},
	} {
		req.ConversationID, req.Instructions = "c", "x"
		if code, _ := post(t, hs.URL, req); code != api.CodeBadRequest {
			t.Errorf("%s: refused with %q, want bad_request", name, code)
		}
	}
}

// A steer may bring decisions alone: the notice comes before the next
// model call, with no user message.
// F-CALL-07 2, A2. F-CLIENT-04.
// F-CTL-01 A3.
func TestSteerDecisions(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ sleep 1", "Refunded."}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	c := &client.Client{URL: hs.URL + "/invocations"}
	steered := make(chan error, 1)
	go func() {
		time.Sleep(300 * time.Millisecond)
		steered <- c.Steer(context.Background(), "c", "t", client.Message{Decisions: []api.Decision{
			{Call: api.Call{Source: "shop", Tool: "refund", Input: json.RawMessage(`{"id":"SN-7"}`)}, Error: "the payment provider is down"},
		}})
	}()
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", TurnID: "t", Instructions: "x", History: []agent.Message{agent.User("go")}})
	if err := <-steered; err != nil {
		t.Fatal(err)
	}
	want := `[shop refund {"id":"SN-7"}, which was waiting for a person, was approved, but failed]` + "\nthe payment provider is down"
	var users []string
	for _, msg := range res.Messages {
		if msg.Role == agent.RoleUser {
			users = append(users, msg.Content)
		}
	}
	if len(users) != 1 || users[0] != want || !res.Messages[2].Notice {
		t.Fatalf("user messages: %q", users)
	}
}

// A decision whose call input or output is not JSON, or whose attachment
// is not at an allowed origin, is refused; a whole one is not.
// F-CALL-07 E2, E3, E5.
// F-ATT-01 E2.
func TestCheckDecisions(t *testing.T) {
	call := api.Call{Source: "shop", Tool: "refund"}
	origins := []string{"https://bucket.example.com"}
	for name, c := range map[string]struct {
		d    api.Decision
		want string
	}{
		"whole":          {api.Decision{Call: call, Output: json.RawMessage(`{"refund_id":"R-1"}`), Attachments: []api.Attachment{{Name: "receipt.pdf", URL: "https://bucket.example.com/r?sig=x"}}}, ""},
		"input":          {api.Decision{Call: api.Call{Source: "shop", Tool: "refund", Input: json.RawMessage(`{"id":`)}}, "its call's input is not JSON"},
		"output":         {api.Decision{Call: call, Output: json.RawMessage(`R-1`)}, "its output is not JSON"},
		"attachment URL": {api.Decision{Call: call, Attachments: []api.Attachment{{Name: "r.pdf", URL: "http://169.254.169.254/r"}}}, "attachment"},
	} {
		got := checkDecisions(origins, []api.Decision{c.d})
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// An approved decision's files, when the sandbox did not start, are named
// in the notice as not fetched rather than dropped.
// F-CALL-07 A4.
func TestDecisionFilesNoSandbox(t *testing.T) {
	env := &turnSandbox{done: make(chan struct{}), err: errors.New("the sandbox did not start")}
	close(env.done)
	d := api.Decision{
		Call:        api.Call{ID: "c-9", Source: "shop", Tool: "refundOrder", Input: json.RawMessage(`{"id":"SN-7"}`)},
		Output:      json.RawMessage(`{"refund_id":"R-552"}`),
		Attachments: []api.Attachment{{Name: "receipt.pdf", URL: "http://files.example/receipt.pdf?sig=x"}},
	}
	add := decider(env, []string{"http://files.example"}, 1<<20)(t.Context(), []api.Decision{d})
	if len(add) != 1 || !strings.Contains(add[0].Content, "receipt.pdf, which could not be fetched") || strings.Contains(add[0].Content, "sig=x") {
		t.Fatalf("notice: %+v", add)
	}
}
