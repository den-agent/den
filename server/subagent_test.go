package server

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/client"
)

// subagentSource is a source with a tool that changes nothing and one that
// does, which records who called each.
func subagentSource(mu *sync.Mutex, callers map[string]string) *client.Source {
	record := func(ctx context.Context) {
		mu.Lock()
		defer mu.Unlock()
		c := client.CallOf(ctx)
		callers[c.Tool] = "agent=" + c.Agent
	}
	list := client.NewTool("listOrders", "List orders.", func(ctx context.Context, _ struct{}) ([]string, error) {
		record(ctx)
		return []string{"o1"}, nil
	})
	list.Spec.ReadOnly = true
	closeOrder := client.NewTool("closeOrder", "Close an order.", func(ctx context.Context, _ struct{}) (struct{}, error) {
		record(ctx)
		return struct{}{}, nil
	})
	return client.NewSource("shop", list, closeOrder)
}

// A subagent runs on a fresh history, in a sandbox whose workspace is
// read-only, with only the tools that change nothing, each of its calls
// named for it; agent-run prints its id at once, the turn waits for it
// after the answer, its answer comes as a notice, and its transcript is
// kept in the workspace.
func TestSubagent(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	parent := &script{steps: []string{"$ agent-run 'Check notes.txt'", "Checked."}}
	subagent := &script{steps: []string{
		"$ cat notes.txt; echo changed > notes.txt",
		"$ shop listOrders; shop closeOrder",
		"$ agent-run 'again'",
		"notes.txt holds ok.",
	}}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "c", "notes.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv, err := New(withTools(Config{Model: parent, SubagentModel: subagent, Subagent: SubagentTask, Store: &dirs{root: root}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	var mu sync.Mutex
	callers := map[string]string{}
	events, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", Subagents: &api.Subagents{}, Effort: "high", History: []agent.Message{agent.User("go")}}, subagentSource(&mu, callers))
	if res.Stop != agent.StopDone || res.Error != "" {
		t.Fatalf("stop %q, error %q", res.Stop, res.Error)
	}
	if got := toolResults(res.Messages); len(got) != 1 || got[0] != "subagent-1 started: its answer comes to you when it ends\n[exit code 0]" {
		t.Fatalf("agent-run printed %q", got)
	}
	if n := notices(res.Messages); len(n) != 1 || !strings.HasPrefix(n[0], "[subagent-1 ended: Check notes.txt]\nnotes.txt holds ok.") {
		t.Fatalf("notices: %q", n)
	}
	if last := res.Messages[len(res.Messages)-1]; last.Role != agent.RoleAssistant || last.Content != "Checked." {
		t.Fatalf("the turn did not go on after the notice: %+v", last)
	}
	data, _ := os.ReadFile(filepath.Join(root, "c", "notes.txt"))
	if string(data) != "ok\n" {
		t.Fatalf("the subagent changed the workspace: %q", data)
	}
	reqs := subagent.requestsSoFar()
	if len(reqs) == 0 {
		t.Fatal("the subagent's model was not called")
	}
	first := reqs[0]
	if first.Effort != "high" || parent.requestsSoFar()[0].Effort != "high" {
		t.Fatalf("effort: the subagent's %q, the turn's %q", first.Effort, parent.requestsSoFar()[0].Effort)
	}
	if len(first.Messages) != 1 || first.Messages[0].Content != "Check notes.txt" {
		t.Fatalf("the subagent's history: %+v", first.Messages)
	}
	if !strings.Contains(first.System, "You are a subagent another agent started") || strings.Contains(first.System, "closeOrder") || !strings.Contains(first.System, "listOrders") {
		t.Fatalf("the subagent's system prompt:\n%s", first.System)
	}
	results := toolResults(reqs[len(reqs)-1].Messages)
	for i, want := range []string{"Read-only file system", "shop has no tool \"closeOrder\"", "agent-run: command not found"} {
		if !strings.Contains(results[i], want) {
			t.Errorf("subagent's result %d does not say %q:\n%s", i, want, results[i])
		}
	}
	if callers["listOrders"] != "agent=subagent-1" || callers["closeOrder"] != "" {
		t.Fatalf("calls: %v", callers)
	}
	var kinds []string
	for _, e := range events {
		if strings.HasPrefix(e.Type, "subagent_") {
			kinds = append(kinds, e.Type+":"+e.Agent)
		}
	}
	want := slices.Concat([]string{"subagent_start:subagent-1"}, slices.Repeat([]string{"subagent_step:subagent-1"}, 4))
	if strings.Join(kinds, " ") != strings.Join(append(want, "subagent_end:subagent-1"), " ") {
		t.Fatalf("subagent events: %v", kinds)
	}
	transcript, err := os.ReadFile(filepath.Join(root, "c", subagentDir, "subagent-1.md"))
	if err != nil || !strings.Contains(string(transcript), "notes.txt holds ok.") {
		t.Fatalf("transcript: %v\n%s", err, transcript)
	}
}

// In SubagentRequest mode a subagent reads what the user wrote, then its
// task.
func TestSubagentReadsTheUser(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	parent := &script{steps: []string{"$ agent-run 'Check the list.'", "Checked."}}
	subagent := &script{steps: []string{"Fine."}}
	srv, err := New(withTools(Config{Model: parent, SubagentModel: subagent, Subagent: SubagentRequest, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	history := []agent.Message{agent.User("Make a list of three fruits."), {Role: agent.RoleAssistant, Content: "Done."}, agent.User("Check it before I send it.")}
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", Subagents: &api.Subagents{}, History: history})
	if res.Stop != agent.StopDone {
		t.Fatalf("stop %q, error %q", res.Stop, res.Error)
	}
	reqs := subagent.requestsSoFar()
	want := msgSubagentTask("Check the list.", []string{"Make a list of three fruits.", "Check it before I send it."})
	if len(reqs) != 1 || reqs[0].Messages[0].Content != want {
		t.Fatalf("the subagent read:\n%s", reqs[0].Messages[0].Content)
	}
}

// agent-steer adds a message to the task of a running subagent, which
// reads it before its next model call; its answer comes as a notice.
func TestSubagentSteer(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	parent := &script{steps: []string{
		"$ agent-run 'Check notes.txt'",
		"$ sleep 1; agent-steer subagent-1 'Also check todo.txt'",
		"Checked.",
	}}
	subagent := &script{steps: []string{"$ sleep 3", "Both hold ok."}}
	srv, err := New(withTools(Config{Model: parent, SubagentModel: subagent, Subagent: SubagentTask, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", Subagents: &api.Subagents{}, History: []agent.Message{agent.User("go")}})
	if res.Stop != agent.StopDone || res.Error != "" {
		t.Fatalf("stop %q, error %q", res.Stop, res.Error)
	}
	results := toolResults(res.Messages)
	if len(results) < 2 || !strings.Contains(results[0], "subagent-1 started") || !strings.Contains(results[1], "subagent-1 reads it before its next step") {
		t.Fatalf("results: %q", results)
	}
	reqs := subagent.requestsSoFar()
	if len(reqs) != 2 {
		t.Fatalf("the subagent's model was called %d times", len(reqs))
	}
	last := reqs[1].Messages[len(reqs[1].Messages)-1]
	if last.Role != agent.RoleUser || last.Content != "Also check todo.txt" {
		t.Fatalf("the subagent's last message: %+v", last)
	}
	if !strings.Contains(agent.RenderMessages(res.Messages), "Both hold ok.") {
		t.Fatalf("the answer did not come back:\n%s", agent.RenderMessages(res.Messages))
	}
}

// agent-stop ends a subagent and returns once it has; its notice says why
// it stopped, and the subagent takes no more steers.
func TestSubagentStop(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	parent := &script{steps: []string{
		"$ agent-run 'Check notes.txt'",
		"$ sleep 1; agent-stop subagent-1; agent-steer subagent-1 more; agent-stop subagent-9",
		"Stopped.",
	}}
	subagent := &script{steps: []string{"$ sleep 60", "Never."}}
	srv, err := New(withTools(Config{Model: parent, SubagentModel: subagent, Subagent: SubagentTask, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	began := time.Now()
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", Subagents: &api.Subagents{}, History: []agent.Message{agent.User("go")}})
	if res.Stop != agent.StopDone || res.Error != "" {
		t.Fatalf("stop %q, error %q", res.Stop, res.Error)
	}
	if d := time.Since(began); d > 30*time.Second {
		t.Fatalf("the turn took %s: the subagent was not stopped", d)
	}
	all := agent.RenderMessages(res.Messages)
	for _, want := range []string{"agent-stop: subagent-1 ended", `no subagent "subagent-1" is running`, `no subagent "subagent-9" is running`, msgSubagentStoppedByAgent} {
		if !strings.Contains(all, want) {
			t.Errorf("the turn does not say %q:\n%s", want, all)
		}
	}
}

// A fork reads the turn's history and the steps it has finished, then
// its task; agent-run --fork is refused where forks are not offered, and
// with SubagentForkAlways every agent-run forks.
func TestSubagentFork(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	for _, tc := range []struct {
		mode, cmd string
		fork      bool
	}{
		{SubagentForkChoose, "agent-run --fork 'Go on'", true},
		{SubagentForkChoose, "agent-run 'Go on'", false},
		{SubagentForkAlways, "agent-run 'Go on'", true},
		{"", "agent-run --fork 'Go on'", false},
	} {
		t.Run(tc.mode+" "+tc.cmd, func(t *testing.T) {
			parent := &script{steps: []string{"$ echo earlier", "$ " + tc.cmd, "Done."}}
			sub := &script{steps: []string{"Gone on."}}
			srv, err := New(withTools(Config{Model: parent, SubagentModel: sub, Subagent: SubagentTask, SubagentFork: tc.mode, Store: &dirs{root: t.TempDir()}}))
			if err != nil {
				t.Fatal(err)
			}
			hs := httptest.NewServer(srv)
			defer hs.Close()
			_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", Subagents: &api.Subagents{}, History: []agent.Message{agent.User("go")}})
			if res.Stop != agent.StopDone || res.Error != "" {
				t.Fatalf("stop %q, error %q", res.Stop, res.Error)
			}
			reqs := sub.requestsSoFar()
			if tc.mode == "" {
				if len(reqs) != 0 || !strings.Contains(toolResults(res.Messages)[1], msgSubagentNoFork) {
					t.Fatalf("--fork was not refused: %q", toolResults(res.Messages))
				}
				return
			}
			if len(reqs) != 1 {
				t.Fatalf("the subagent's model was called %d times", len(reqs))
			}
			msgs := reqs[0].Messages
			if !tc.fork {
				if len(msgs) != 1 || msgs[0].Content != "Go on" {
					t.Fatalf("a fresh subagent read %+v", msgs)
				}
				return
			}
			// go, the earlier step's call and result, the task
			if len(msgs) != 4 || msgs[0].Content != "go" || !strings.Contains(msgs[2].Content, "earlier") || msgs[3].Content != msgSubagentFork("Go on") {
				t.Fatalf("the fork read %+v", msgs)
			}
		})
	}
}

// notices returns the text of the notices in msgs.
func notices(msgs []agent.Message) []string {
	var out []string
	for _, m := range msgs {
		if m.Notice {
			out = append(out, m.Content)
		}
	}
	return out
}

// A subagent started in the shell's background, its output sent to a file,
// is still waited for, and its answer still comes as a notice (E0063).
func TestSubagentInTheBackground(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	// The sleep stands for the model's next call, which takes far longer
	// than agent-run takes to reach the runtime: bash's exit no longer
	// waits for what it left running.
	parent := &script{steps: []string{"$ agent-run 'Check notes.txt' > /tmp/a.txt & sleep 0.5", "Started; I will report.", "Checked."}}
	subagent := &script{steps: []string{"$ sleep 2", "All ok."}}
	srv, err := New(withTools(Config{Model: parent, SubagentModel: subagent, Subagent: SubagentTask, Store: &dirs{root: t.TempDir()}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	_, res := start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", Subagents: &api.Subagents{}, History: []agent.Message{agent.User("go")}})
	if res.Stop != agent.StopDone || res.Error != "" {
		t.Fatalf("stop %q, error %q", res.Stop, res.Error)
	}
	if n := notices(res.Messages); len(n) != 1 || !strings.Contains(n[0], "All ok.") {
		t.Fatalf("notices: %q", n)
	}
	if last := res.Messages[len(res.Messages)-1]; last.Content != "Checked." {
		t.Fatalf("last message: %+v", last)
	}
}
