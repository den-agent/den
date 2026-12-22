package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/telemetry/telemetrytest"
)

// summaryReply has every heading a compaction's summary needs.
const summaryReply = "## Goal\nx\n## Constraints and preferences\nx\n## Progress\n### Done\nx\n### In progress\nx\n### Blocked\nx\n## Decisions\nx\n## Next steps\nx\n## Critical context\nx"

// A turn over its size limit is compacted: the compacted part is saved
// in the workspace, where the marker says it is.
// F-CTX-03 5, 6, 7.
func TestCompaction(t *testing.T) {
	m := &script{steps: []string{summaryReply, "$ head -c 40 /workspace/.agent/history/0001.md", "done"}}
	hs, ws := setup(t, m)
	big := strings.Repeat("a long earlier answer\n", 500)
	req := api.TurnRequest{
		ConversationID: "compact", Instructions: "You help.", Model: "m", ContextWindow: 4000,
		History: []agent.Message{agent.User("first request"), {Role: agent.RoleAssistant, Content: big}, agent.User("second request")},
	}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, NewModel: func(string, string) agent.Model { return m }, Store: ws}))
	if err != nil {
		t.Fatal(err)
	}
	hs.Config.Handler = srv
	_, res := start(t, hs.URL, req)
	if res.Error != "" || res.Stop != agent.StopDone || len(res.Messages) == 0 {
		t.Fatalf("result %+v", res)
	}
	c := res.Messages[0].Compaction
	if c == nil || len(c.Transcripts) != 1 || c.Transcripts[0] != "/workspace/.agent/history/0001.md" {
		t.Fatalf("first message %+v", res.Messages[0])
	}
	data, err := os.ReadFile(filepath.Join(ws.root, "compact", ".agent", "history", "0001.md"))
	if err != nil || !strings.Contains(string(data), "first request") {
		t.Errorf("transcript %q, %v", data, err)
	}
	if out := toolResults(res.Messages); len(out) != 1 || !strings.Contains(out[0], "=== user") {
		t.Errorf("the model read %q from the transcript", out)
	}
}

// F-MEM-02 3, 4, A2.
func TestMemoryChange(t *testing.T) {
	ok := outcome{status: http.StatusOK, output: []byte(`{"added":["m3","m4"]}`)}
	ch := memoryChange(`{"delete":["m1"],"add":["one","two"]}`, ok)
	if ch == nil || ch.Delete[0] != "m1" || ch.Add[1] != (agent.Note{ID: "m4", Text: "two"}) {
		t.Errorf("change %+v", ch)
	}
	for _, out := range []outcome{{status: http.StatusBadRequest}, {status: http.StatusOK, pending: true, output: ok.output}, {status: http.StatusOK, output: []byte(`{"added":["m3"]}`)}} {
		if ch := memoryChange(`{"delete":["m1"],"add":["one","two"]}`, out); ch != nil {
			t.Errorf("%+v: change %+v, want none", out, ch)
		}
	}
}

// A compaction is a span in the turn, which holds none of the history or
// the summary.
// F-CTX-03.
func TestCompactTrace(t *testing.T) {
	rec := telemetrytest.Record(t)
	m := &script{steps: []string{strings.ReplaceAll(summaryReply, "\nx", "\nsecret summary"), "secret answer"}}
	hs, ws := setup(t, m)
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: ws, CompactAt: 50}))
	if err != nil {
		t.Fatal(err)
	}
	hs.Config.Handler = srv
	_, res := start(t, hs.URL, api.TurnRequest{
		ConversationID: "c", Instructions: "You help.",
		History: []agent.Message{agent.User("secret question " + strings.Repeat("x", 600))},
	})
	if res.Stop != agent.StopDone || len(res.Messages) == 0 || res.Messages[0].Compaction == nil {
		t.Fatalf("not compacted: %+v", res)
	}
	compact := telemetrytest.Find(t, rec, "compact")
	telemetrytest.ChildOf(t, compact, telemetrytest.Find(t, rec, "invoke_agent").SpanContext())
	for _, a := range compact.Attributes() {
		if strings.Contains(a.Value.String(), "secret") {
			t.Errorf("compact holds content in %s", a.Key)
		}
	}
}

// A turn that asks for a compaction compacts a short history that ends
// with an answer, saves the transcript and ends with no other model call.
// It takes no steer or pause while it runs.
// F-TURN-01 A2.
// F-CTX-04 1, 2. R-CTX-12.
// F-CTL-01 E6.
func TestCompactNow(t *testing.T) {
	m := &script{steps: []string{summaryReply, "never"}, wait: make(chan struct{})}
	hs, ws := setup(t, m)
	history := []agent.Message{agent.User("first request"), {Role: agent.RoleAssistant, Content: "the answer"}}
	done := make(chan []event)
	go func() {
		_, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", TurnID: "t1", Instructions: "You help.", History: history, Compact: &api.Compact{Focus: "the answer"}})
		done <- events
	}()
	time.Sleep(300 * time.Millisecond) // the summary call waits
	for _, action := range []string{"steer", "pause"} {
		if code := control(t, hs.URL, action, api.ControlRequest{TurnID: "t1", Content: "more"}); code != api.CodeBadRequest {
			t.Errorf("%s: %q, want bad_request", action, code)
		}
	}
	close(m.wait)
	events := <-done
	var res api.TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)
	if res.Error != "" || res.Stop != agent.StopDone || len(res.Messages) != 1 || res.Messages[0].Compaction == nil || len(m.reqs) != 1 {
		t.Fatalf("result %+v, %d model calls", res, len(m.reqs))
	}
	if c := res.Messages[0].Compaction; len(c.Transcripts) != 1 {
		t.Errorf("transcripts %v", c.Transcripts)
	}
	if ask := m.reqs[0].Messages; !strings.Contains(ask[len(ask)-1].Content, "<focus>\nthe answer\n</focus>") {
		t.Errorf("the ask has no focus: %q", ask[len(ask)-1].Content)
	}
	if data, err := os.ReadFile(filepath.Join(ws.root, "c", ".agent", "history", "0001.md")); err != nil || !strings.Contains(string(data), "first request") {
		t.Errorf("transcript %q, %v", data, err)
	}

	stored := slices.Concat(history, res.Messages)
	for want, req := range map[string]api.TurnRequest{
		"nothing to compact":   {History: stored, Compact: &api.Compact{}},
		"takes no attachments": {History: history, Compact: &api.Compact{}, Attachments: []api.Attachment{{Name: "a.txt", URL: "http://x/a"}}},
		"more than 2000":       {History: history, Compact: &api.Compact{Focus: strings.Repeat("x", 2001)}},
	} {
		req.ConversationID, req.Instructions = "c", "You help."
		data, _ := json.Marshal(api.Invocation{Turn: &req})
		if _, refusal := invoke(t, hs.URL, data); refusal.Code != api.CodeBadRequest || !strings.Contains(refusal.Error, want) {
			t.Errorf("refusal %+v, want one that says %q", refusal, want)
		}
	}
}

// A workspace that starts empty gets back the transcripts its history's
// markers name, as they were saved; one that has them keeps its own.
// F-TURN-01 A3.
// F-CTX-05 1, 2, A2.
func TestTranscriptsWrittenAgain(t *testing.T) {
	m := &script{steps: []string{"ok", "ok"}}
	hs, ws := setup(t, m)
	marker := agent.Message{Role: agent.RoleUser, Notice: true, Compaction: &agent.Compaction{
		Number: 1, Keep: 2, Summary: "## Goal\nx", Transcripts: []string{"/workspace/.agent/history/0001.md"},
	}}
	history := []agent.Message{
		agent.User("the old question"),
		{Role: agent.RoleAssistant, Content: "the old answer"},
		agent.User("a kept question"),
		{Role: agent.RoleAssistant, Content: "a kept answer"},
		marker, agent.User("and now?"),
	}
	file := filepath.Join(ws.root, "c", ".agent", "history", "0001.md")
	// Started empty (no version to start from): written again.
	start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: history})
	data, err := os.ReadFile(file)
	if err != nil || string(data) != agent.Transcript(history, 4, false) || !strings.Contains(string(data), "the old answer") || strings.Contains(string(data), "a kept answer") {
		t.Fatalf("transcript %q, %v", data, err)
	}
	// Restored from a version: what it has stays.
	os.WriteFile(file, []byte("kept"), 0o644)
	start(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: history, Workspace: savedAs("t1", "t2")})
	if data, _ := os.ReadFile(file); string(data) != "kept" {
		t.Fatalf("a restored transcript was written again: %q", data)
	}
}

// A marker that saved no transcript there is skipped; a transcript that
// cannot be written is an error, which the turn only records.
// F-CTX-05 A1, E1.
func TestWriteTranscriptsFails(t *testing.T) {
	marker := func(transcripts ...string) agent.Message {
		return agent.Message{Role: agent.RoleUser, Notice: true, Compaction: &agent.Compaction{Number: 1, Summary: "## Goal\nx", Transcripts: transcripts}}
	}
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeTranscripts(notDir, []agent.Message{agent.User("hi"), marker()}, false); err != nil {
		t.Errorf("a marker with no transcript: %v", err)
	}
	if err := writeTranscripts(notDir, []agent.Message{agent.User("hi"), marker("/workspace/.agent/history/0001.md")}, false); err == nil {
		t.Error("a transcript written into a file")
	}
}

// A link the model left where the runtime writes its own files does not
// lead out of the workspace: the write fails and nothing lands outside.
// R-WS-08.
func TestRuntimeWritesStayInWorkspace(t *testing.T) {
	ws, outside := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, ".agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{historyDir, subagentDir} {
		if err := os.Symlink(outside, filepath.Join(ws, filepath.FromSlash(dir))); err != nil {
			t.Fatal(err)
		}
	}
	marker := agent.Message{Role: agent.RoleUser, Notice: true, Compaction: &agent.Compaction{
		Number: 1, Summary: "## Goal\nx", Transcripts: []string{"/workspace/.agent/history/0001.md"},
	}}
	if err := writeTranscripts(ws, []agent.Message{agent.User("hi"), marker}, false); err == nil {
		t.Error("a compaction transcript was written through a link out of the workspace")
	}
	(&subagents{log: slog.New(slog.DiscardHandler)}).saveTranscript(ws, "subagent-1", []agent.Message{agent.User("hi")})
	if entries, _ := os.ReadDir(outside); len(entries) > 0 {
		t.Errorf("written outside the workspace: %v", entries)
	}
	// A link that stays in the workspace is followed.
	if err := os.Remove(filepath.Join(ws, ".agent", "history")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(ws, "kept"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../kept", filepath.Join(ws, ".agent", "history")); err != nil {
		t.Fatal(err)
	}
	if err := writeTranscripts(ws, []agent.Message{agent.User("hi"), marker}, false); err != nil {
		t.Errorf("a link inside the workspace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "kept", "0001.md")); err != nil {
		t.Error(err)
	}
}

// A pipe the model left where the runtime writes its own files does not
// hold the turn: the write fails, whether or not anything reads the pipe.
// R-WS-08.
func TestRuntimeWritesRefuseAPipe(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, filepath.FromSlash(subagentDir)), 0o755); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(ws, filepath.FromSlash(subagentDir), "subagent-1.md")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatal(err)
	}
	write := func() error {
		done := make(chan error, 1)
		go func() { done <- writeInWorkspace(ws, subagentDir+"/subagent-1.md", []byte("hi")) }()
		select {
		case err := <-done:
			return err
		case <-time.After(5 * time.Second):
			t.Fatal("the write blocked on a pipe")
			return nil
		}
	}
	if err := write(); err == nil {
		t.Error("written into a pipe nothing reads")
	}
	r, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if err := write(); err == nil {
		t.Error("written into a pipe something reads")
	}
}
