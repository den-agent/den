package server

import (
	"context"
	"encoding/json"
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

// note is a background tool whose handler takes its time, or waits until
// release is closed.
func note(release <-chan struct{}) *client.Source {
	return client.NewSource("shop", client.Tool{
		Spec: source.Tool{Name: "note", Summary: "Keep a note.", InputSchema: json.RawMessage(`{"type":"object"}`), Background: true},
		Run: func(ctx context.Context, _ json.RawMessage) (client.Result, error) {
			select {
			case <-release:
				return client.Result{JSON: json.RawMessage(`{"kept":true}`)}, nil
			case <-ctx.Done():
				return client.Result{}, ctx.Err()
			}
		},
	})
}

// A background call returns at once, and its result comes as a notice
// once the model has answered, even when it came before: the turn waits
// for it, then the model reads it.
// F-CALL-04. F-CALL-02 A1.
func TestBackgroundCall(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ shop note", "Answered.", "Noted."}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	release := make(chan struct{})
	go func() { time.Sleep(300 * time.Millisecond); close(release) }()
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("go")}}, note(release))
	got := make([]string, 0, len(res.Messages))
	for _, msg := range res.Messages {
		got = append(got, string(msg.Role)+": "+msg.Content)
	}
	want := []string{
		"assistant: ",
		"tool: went on in the background as call-1, not finished yet: its result comes after you answer. Do not wait for it, and in your answer, say it is under way, not done; once its result comes, say in a line what it did\n[exit code 0]",
		"assistant: Answered.",
		"user: [background call-1 ended: shop note]\n" + `{"kept":true}`,
		"assistant: Noted.",
	}
	if res.Stop != agent.StopDone || strings.Join(got, "\n---\n") != strings.Join(want, "\n---\n") {
		t.Fatalf("stop %q, messages:\n%s", res.Stop, strings.Join(got, "\n---\n"))
	}
	if !res.Messages[3].Notice {
		t.Fatal("the result is not a notice")
	}
}

// A pause while a background call waits ends the turn with a notice that
// the call has no result.
// F-CALL-04 E1.
func TestBackgroundCallPaused(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ shop note", "Answered."}}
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
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", TurnID: "t", Instructions: "x", History: []agent.Message{agent.User("go")}}, note(nil))
	last := res.Messages[len(res.Messages)-1]
	if res.Stop != agent.StopPaused || !last.Notice || !strings.HasPrefix(last.Content, "[background call-1 has no result") {
		t.Fatalf("stop %q, last %+v", res.Stop, last)
	}
}
