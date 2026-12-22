package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/source"
)

// customer is a source whose tool answers with an email it names as a
// value to hide, or with secrets den cannot use.
func customer(secrets []api.Secret, background bool) *client.Source {
	return client.NewSource("shop", client.Tool{
		Spec: source.Tool{Name: "customer", Summary: "Read the customer.", InputSchema: json.RawMessage(`{"type":"object"}`), Background: background},
		Run: func(context.Context, json.RawMessage) (client.Result, error) {
			return client.Result{JSON: json.RawMessage(`{"email":"an.nguyen@example.com"}`), Secrets: secrets}, nil
		},
	})
}

const hiddenEmail = "an.nguyen@example.com"

// A result that names a value to hide: the command gets it as it is, so
// a pipe works on it; the model reads its mark and a line that names its
// variable, which a later command uses; nothing the turn returns holds it.
// F-CALL-02 A5. R-SEC-04.
func TestResultSecrets(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ shop customer; shop customer | wc -c", `$ printf %s "$EMAIL_1" | wc -c`, "Done."}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	events, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("email?")}},
		customer([]api.Secret{{Name: "EMAIL_1", Value: hiddenEmail}}, false))
	if res.Error != "" || len(res.Messages) != 5 {
		t.Fatalf("%+v", res)
	}
	note := msgResultHid("shop", "customer", []string{"EMAIL_1"})
	want := `{"email":"[hidden: EMAIL_1]"}` + "\n" + note + "\n34\n[exit code 0]" // the second call hid nothing new
	if got := res.Messages[1].Content; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := res.Messages[3].Content; got != "21\n[exit code 0]" {
		t.Errorf("the variable: %q", got)
	}
	b, _ := json.Marshal(events)
	r, _ := json.Marshal(res)
	for what, s := range map[string]string{"events": string(b), "result": string(r)} {
		if strings.Contains(s, hiddenEmail) {
			t.Errorf("the %s hold the value", what)
		}
	}
	for _, req := range m.reqs {
		for _, msg := range req.Messages {
			if strings.Contains(msg.Content, hiddenEmail) {
				t.Errorf("the model read the value: %q", msg.Content)
			}
		}
	}
}

// A result whose values den cannot hide fails the call: the command gets
// no output, and the model reads why.
// F-CALL-02 E13.
func TestResultSecretsRefused(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ shop customer", "Done."}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("email?")}},
		customer([]api.Secret{{Name: "EMAIL_1", Value: "short"}}, false))
	got := res.Messages[1].Content
	if !strings.Contains(got, "den cannot hide") || strings.Contains(got, hiddenEmail) || !strings.HasSuffix(got, "[exit code 1]") {
		t.Errorf("got %q", got)
	}
}

// A background call's result hides its values in the notice, which names
// them after the output.
// F-CALL-04 A2.
func TestBackgroundResultSecrets(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	m := &script{steps: []string{"$ shop customer", "Asked.", "Done."}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("email?")}},
		customer([]api.Secret{{Name: "EMAIL_1", Value: hiddenEmail}}, true))
	if len(res.Messages) != 5 {
		t.Fatalf("%+v", res)
	}
	want := "[background call-1 ended: shop customer]\n" + `{"email":"[hidden: EMAIL_1]"}` + "\n" + msgResultHid("shop", "customer", []string{"EMAIL_1"})
	if got := res.Messages[3].Content; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
