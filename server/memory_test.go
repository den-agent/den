package server

import (
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
)

// The newest user message's notes must fit the budget, one line each, or
// the turn gets a 400 with no stream. An earlier message's notes are not
// checked, so a conversation stored under a larger budget still runs.
func TestMemoryChecked(t *testing.T) {
	user := func(content string, notes ...string) agent.Message {
		m := agent.User(content)
		m.Memory = notes
		return m
	}
	long := strings.Repeat("x", 40)
	for _, tc := range []struct {
		name    string
		history []agent.Message
		refused bool
	}{
		{"over the budget", []agent.Message{user("go", long, long)}, true},
		{"a line break", []agent.Message{user("go", "one\ntwo")}, true},
		{"an empty note", []agent.Message{user("go", " ")}, true},
		{"fits", []agent.Message{user("go", long)}, false},
		{"an earlier message over it", []agent.Message{user("hi", long, long), {Role: agent.RoleAssistant, Content: "hello"}, user("go", long)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := exec.LookPath("bwrap"); err != nil && !tc.refused {
				t.Skip("no bwrap")
			}
			srv, err := New(Config{Model: &script{steps: []string{"done"}}, Store: &dirs{root: t.TempDir()}, MaxMemoryBytes: 60})
			if err != nil {
				t.Fatal(err)
			}
			hs := httptest.NewServer(srv)
			defer hs.Close()
			code, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: tc.history})
			switch {
			case tc.refused && (code != api.CodeBadRequest || len(events) != 0):
				t.Fatalf("code %q, %d events; want bad_request and no stream", code, len(events))
			case !tc.refused && code != "":
				t.Fatalf("refused with %q", code)
			default:
			}
		})
	}
}
