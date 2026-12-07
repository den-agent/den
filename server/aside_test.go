package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
)

// aside asks aside of turn t1 in conversation "c", and returns den's
// answer and the code of its refusal, if any.
func aside(t *testing.T, base, turn, question string) (answer api.AsideAnswer, refused string) {
	t.Helper()
	data, _ := json.Marshal(api.Invocation{Control: &api.ControlRequest{ConversationID: "c", TurnID: turn, Action: api.ActionAside, Content: question}})
	resp, err := http.Post(base+"/invocations", "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		api.AsideAnswer

		Code string `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out.AsideAnswer, out.Code
}

// A question asked aside while a command runs is answered from the turn
// as it stands, and the turn goes on as if it was not asked.
// F-CTL-03 1, 2, 3, 4, 5, E1, E2.
// F-CLIENT-04 2.
func TestAsideControl(t *testing.T) {
	m := &script{steps: []string{"$ echo halfway; sleep 1.5; echo slept", "I am waiting for sleep.", "Done."}}
	hs, _ := setup(t, m)
	done := make(chan []event)
	go func() {
		_, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", TurnID: "t1", Instructions: "x", History: []agent.Message{agent.User("go")}})
		done <- events
	}()
	time.Sleep(500 * time.Millisecond) // let the command start running
	if _, code := aside(t, hs.URL, "t1", "  "); code != api.CodeBadRequest {
		t.Errorf("an empty question: %q", code)
	}
	if _, code := aside(t, hs.URL, "other", "what now?"); code != api.CodeNoTurn {
		t.Errorf("another turn: %q", code)
	}
	ans, code := aside(t, hs.URL, "t1", "What are you doing?")
	if code != "" || ans.Answer != "I am waiting for sleep." || ans.Error != "" {
		t.Fatalf("answer %+v, refused %q", ans, code)
	}
	events := <-done
	var res api.TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)

	reqs := m.requestsSoFar()
	ask := reqs[1].Messages
	if n := len(ask); n != 4 || !strings.HasPrefix(ask[2].Content, "[still running: it started") || !strings.HasSuffix(ask[2].Content, "; its output so far:]\nhalfway") ||
		!ask[3].Notice || !strings.HasSuffix(ask[3].Content, "<question>\nWhat are you doing?\n</question>") {
		t.Fatalf("the aside's request: %+v", ask)
	}
	if reqs[1].System != reqs[0].System {
		t.Error("the aside's system prompt is not the turn's")
	}
	if res.Stop != agent.StopDone || len(res.Messages) != 3 || res.Messages[1].Content != "halfway\nslept\n[exit code 0]" || res.Messages[2].Content != "Done." {
		t.Fatalf("result %+v", res)
	}
	for _, msg := range reqs[2].Messages {
		if strings.Contains(msg.Content, "What are you doing?") {
			t.Fatal("the aside reached the turn's history")
		}
	}
	for _, e := range events {
		if strings.Contains(e.data, "waiting for sleep") {
			t.Fatalf("the answer is on the turn's stream: %s", e.name)
		}
	}
	if _, code := aside(t, hs.URL, "t1", "and now?"); code != api.CodeNoTurn {
		t.Errorf("after the turn: %q", code)
	}
}

// A turn with aside makes one model call of the history it is sent, and
// adds nothing: no sandbox, no workspace saved.
// F-TURN-01 A7.
// F-CTL-03 4, 5.
func TestAsideTurn(t *testing.T) {
	m := &script{steps: []string{"I checked March.", "never"}}
	hs, ws := setup(t, m)
	history := []agent.Message{agent.User("check the orders"), {Role: agent.RoleAssistant, Content: "Done: 3 late."}}
	for name, turn := range map[string]api.TurnRequest{
		"empty question": {Aside: &api.Aside{Question: " "}},
		"with compact":   {Aside: &api.Aside{Question: "why?"}, Compact: &api.Compact{}},
		"ends with calls": {Aside: &api.Aside{Question: "why?"}, History: []agent.Message{
			agent.User("go"), {Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "c1", Name: "bash", Input: "{}"}}},
		}},
	} {
		turn.ConversationID, turn.Instructions = "c", "x"
		if turn.History == nil {
			turn.History = history
		}
		if code, _ := post(t, hs.URL, turn); code != api.CodeBadRequest {
			t.Errorf("%s: %q", name, code)
		}
	}
	code, events := post(t, hs.URL, api.TurnRequest{
		ConversationID: "c", TurnID: "t2", Instructions: "x", History: history,
		Aside: &api.Aside{Question: "Which month did you check?"}, Workspace: savedAs("v1", "v2"),
	})
	if code != "" {
		t.Fatal(code)
	}
	var res api.TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)
	if res.Aside != "I checked March." || len(res.Messages) != 0 || res.Stop != agent.StopDone || res.Error != "" || res.Workspace != nil {
		t.Fatalf("result %+v", res)
	}
	if len(events) != 1 || len(m.reqs) != 1 || len(ws.saved) != 0 {
		t.Fatalf("%d events, %d model calls, saved %v", len(events), len(m.reqs), ws.saved)
	}
	last := m.reqs[0].Messages[len(m.reqs[0].Messages)-1]
	if !last.Notice || !strings.Contains(last.Content, "Which month did you check?") {
		t.Fatalf("last message %+v", last)
	}
}
