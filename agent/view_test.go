package agent

import (
	"flag"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := "testdata/" + name + ".golden"
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if got != string(want) {
		t.Errorf("%s changed; run go test -update and review the diff\n%s", path, got)
	}
}

// A three-turn history whose last turn is in the middle of a tool loop.
// Every user message carries its context, the first and the third their
// notes (a later set replaces an earlier one), the second the skills its
// user chose, and only the loop in progress
// keeps its reasoning, a steer in it included. Nothing else changes, no matter how long or old the
// history is.
func TestViewGolden(t *testing.T) {
	big := strings.Repeat("order line\n", 100)
	turn := func(n int, result string, isErr bool) []Message {
		id := fmt.Sprint("c", n)
		return []Message{
			{Role: RoleUser, Context: fmt.Sprintf("now: 2026-11-2%d 10:00 ICT\nstaff: Lan (support)", n), Content: fmt.Sprint("question ", n)},
			{Role: RoleAssistant, Reasoning: fmt.Sprint("thinking ", n), ToolCalls: []ToolCall{{ID: id, Name: "echo", Input: `{"text":"x"}`}}},
			{Role: RoleTool, ToolCallID: id, Content: result, IsError: isErr},
			{Role: RoleAssistant, Reasoning: "done thinking", Content: fmt.Sprint("answer ", n)},
		}
	}
	var history []Message
	history = append(history, turn(1, big, false)...)
	history = append(history, turn(2, "get order: pq: connection refused", true)...)
	history = append(history, turn(3, "short result", false)...)
	history[0].Memory = []Note{{"m1", "Wants amounts in a table."}, {"m2", "Calls the north warehouse \"HN\"."}}
	history[4].Skills = []string{"finance-report", "memo-format"}
	history[8].Memory = []Note{{"m2", "Calls the north warehouse \"HN\"."}, {"m3", "Wants amounts in a table, newest first."}}
	// Turn 3 is in the middle of a tool loop, with a steer in it.
	history = append(history[:len(history)-1],
		Message{Role: RoleUser, Content: "only shipped ones"},
		Message{Role: RoleAssistant, Reasoning: "thinking after the steer", ToolCalls: []ToolCall{{ID: "c4", Name: "echo", Input: `{"text":"y"}`}}},
		Message{Role: RoleTool, ToolCallID: "c4", Content: "shipped result"},
	)

	a, _ := newAgent(t, Config{Instructions: "You are ShopNexus's console assistant.\nAnswer in Vietnamese."}, "ok")
	got := a.View(Turn{History: history})
	golden(t, "view", Render(got))

	// Append-only: the view of a longer history starts with the view of
	// the shorter one, except for reasoning before the new user message.
	next := a.View(Turn{History: append(slices.Clone(history), Message{Role: RoleAssistant, Content: "answer 3"}, User("question 4"))})
	for i, m := range got.Messages {
		m.Reasoning = ""
		if !reflect.DeepEqual(m, next.Messages[i]) {
			t.Fatalf("message %d changed in the next turn:\n%+v\n%+v", i, m, next.Messages[i])
		}
	}
}
