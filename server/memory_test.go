package server

import (
	"fmt"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/sandbox"
)

// A note may have 200 characters, counted as characters, not bytes.
// F-MEM-01 E1.
func TestNoteLength(t *testing.T) {
	ok := []agent.Note{{ID: "m1", Text: strings.Repeat("ê", 200)}}
	if p := memoryProblem(ok, 64<<10); p != "" {
		t.Fatalf("200 characters: %s", p)
	}
	long := []agent.Note{{ID: "m1", Text: strings.Repeat("ê", 201)}}
	if p := memoryProblem(long, 64<<10); !strings.Contains(p, "201 characters") {
		t.Fatalf("201 characters: %q", p)
	}
}

// A turn with den's memory tool may not have a source of its own named
// memory.
// F-MEM-02 E1, A1.
func TestMemoryToolName(t *testing.T) {
	if _, problem := withMemoryTool([]api.Source{{Name: api.MemorySource}}, true); problem == "" {
		t.Fatal("a caller's source named memory was taken")
	}
	if list, problem := withMemoryTool([]api.Source{{Name: api.MemorySource}}, false); problem != "" || len(list) != 1 {
		t.Fatalf("without the memory tool: %v, %q", list, problem)
	}
}

// The newest user message's notes must fit the budget, one line each, or
// the turn gets a 400 with no stream. An earlier message's notes are not
// checked, so a conversation stored under a larger budget still runs.
// F-MEM-01 1, 2, E1, E2. R-MEM-01.
func TestMemoryChecked(t *testing.T) {
	user := func(content string, texts ...string) agent.Message {
		m := agent.User(content)
		for i, t := range texts {
			m.Memory = append(m.Memory, agent.Note{ID: fmt.Sprint("m", i+1), Text: t})
		}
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
		{"no id", []agent.Message{{Role: agent.RoleUser, Content: "go", Memory: []agent.Note{{Text: "x"}}}}, true},
		{"two notes with one id", []agent.Message{{Role: agent.RoleUser, Content: "go", Memory: []agent.Note{{ID: "a", Text: "x"}, {ID: "a", Text: "y"}}}}, true},
		{"fits", []agent.Message{user("go", long)}, false},
		{"an earlier message over it", []agent.Message{user("hi", long, long), {Role: agent.RoleAssistant, Content: "hello"}, user("go", long)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := exec.LookPath("bwrap"); err != nil && !tc.refused {
				t.Skip("no bwrap")
			}
			srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: &script{steps: []string{"done"}}, Store: &dirs{root: t.TempDir()}, MaxMemoryBytes: 60})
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

// The memory tool's output schema refuses an id the next message's notes
// could not have, so the caller finds out on its first call.
// F-MEM-02 3. R-MEM-02.
func TestMemoryToolOutput(t *testing.T) {
	tl, err := compileTool(memoryTool)
	if err != nil {
		t.Fatal(err)
	}
	if p := tl.output.CheckValue(`{"added":["m7"]}`); p != "" {
		t.Fatalf("a short id: %s", p)
	}
	if p := tl.output.CheckValue(`{"added":["0b5c8f9e-2d4a-4c1e-9f3b-7a6d5e4c3b2a"]}`); p == "" {
		t.Fatal("a UUID passed")
	}
}
