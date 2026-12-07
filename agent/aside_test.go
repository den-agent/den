package agent

import (
	"context"
	"strings"
	"testing"
	"time"
)

// F-CTL-03 3, 4, 5.
// R-CTL-07, R-CTL-08.
func TestAsideMidStep(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	block := NewTool("block", "Wait.", func(context.Context, struct{}) (string, error) {
		close(started)
		<-release
		return "blocked", nil
	})
	a, m := newAgent(t, Config{Tools: []Tool{echoTool(), block}},
		"tool:echo:{\"text\":\"a\"}\ntool:block:{}\ntool:echo:{\"text\":\"b\"}", "I ran echo and I am waiting for block.", "done")
	live := &Live{}
	if h, _ := live.History(time.Now(), nil); h != nil {
		t.Fatalf("history before the loop: %v", h)
	}
	done := make(chan Result)
	go func() {
		res, err := a.Run(context.Background(), Turn{History: []Message{User("go")}, Live: live}, nil)
		if err != nil {
			t.Error(err)
		}
		done <- res
	}()
	<-started

	peek := func(c ToolCall) (string, bool, bool) { return "waiting on " + c.Name + "\n", false, c.Name == "block" }
	msgs, midStep := live.History(time.Now(), peek)
	if !midStep || roles(msgs) != "user,assistant,tool,tool,tool" {
		t.Fatalf("mid step %v: %s", midStep, roles(msgs))
	}
	if msgs[2].Content != "echo: a" || msgs[3].Content != "[still running: it started 0s ago and has no result yet; its output so far:]\nwaiting on block" || msgs[4].Content != msgCallNotStarted {
		t.Fatalf("results: %q, %q, %q", msgs[2].Content, msgs[3].Content, msgs[4].Content)
	}
	answer, used, err := a.Aside(context.Background(), msgs, "  What are you doing?  ", []string{"[background job 1 is still running: make]"})
	if err != nil || answer != "I ran echo and I am waiting for block." || used.InputTokens != 5 {
		t.Fatalf("answer %q, used %+v, err %v", answer, used, err)
	}
	close(release)
	res := <-done

	ask := m.reqs[1]
	if ask.System != m.reqs[0].System || len(ask.Tools) != len(m.reqs[0].Tools) {
		t.Fatal("the aside's request has another system prompt or tools than the turn's")
	}
	last := ask.Messages[len(ask.Messages)-1]
	if !last.Notice || !strings.Contains(last.Content, "\n[background job 1 is still running: make]\n<question>\nWhat are you doing?\n</question>") {
		t.Fatalf("notice: %q", last.Content)
	}
	if got := roles(res.Messages); got != "assistant,tool,tool,tool,assistant" {
		t.Fatalf("the turn added %s", got)
	}
	for _, msg := range m.reqs[2].Messages {
		if strings.Contains(msg.Content, "What are you doing?") || strings.Contains(msg.Content, "still running") {
			t.Fatal("the aside reached the turn's history")
		}
	}
	if h, mid := live.History(time.Now(), peek); mid || len(h) != 6 {
		t.Fatalf("after the turn: mid step %v, %d messages", mid, len(h))
	}
}

// F-CTL-03 E4, E5.
func TestAsideRefused(t *testing.T) {
	a, _ := newAgent(t, Config{}, `tool:echo:{"text":"x"}`)
	if _, _, err := a.Aside(context.Background(), nil, "why?", nil); err == nil {
		t.Error("an empty history was asked")
	}
	calls := []Message{User("go"), {Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c", Name: "echo", Input: "{}"}}}}
	if _, _, err := a.Aside(context.Background(), calls, "why?", nil); err == nil {
		t.Error("a history that ends with tool calls was asked")
	}
	// The model calls a tool rather than answering.
	if _, _, err := a.Aside(context.Background(), []Message{User("go"), {Role: RoleAssistant, Content: "Done."}}, "why?", nil); err == nil {
		t.Error("a tool call was taken as an answer")
	}
	b, _ := newAgent(t, Config{}, "error")
	if _, _, err := b.Aside(context.Background(), []Message{User("go")}, "why?", nil); err == nil {
		t.Error("a failed model call gave no error")
	}
}

// F-CTL-03 4. F-SEC-02.
func TestAsideMasked(t *testing.T) {
	a, m := newAgent(t, Config{Secrets: map[string]string{"STRIPE_KEY": testKey}}, "The key is "+testKey+".")
	history := []Message{User("use " + testKey), {Role: RoleAssistant, Content: "Done."}}
	answer, _, err := a.Aside(context.Background(), history, "Is "+testKey+" right?", []string{"[job 1: curl -H " + testKey + "]"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(answer, testKey) {
		t.Errorf("answer: %q", answer)
	}
	for _, msg := range m.reqs[0].Messages {
		if strings.Contains(msg.Content, testKey) {
			t.Errorf("the request holds the key: %q", msg.Content)
		}
	}
	if !strings.Contains(history[0].Content, testKey) {
		t.Error("Aside wrote into the caller's history")
	}
}
