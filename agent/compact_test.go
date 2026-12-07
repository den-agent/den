package agent

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/den-agent/harness/telemetry"
	"github.com/den-agent/harness/telemetry/telemetrytest"
)

// summary is a model's reply with every heading a summary needs.
var summary = strings.Join([]string{
	"## Goal", "Report the open orders.", "## Constraints and preferences", "Whole euros.", "## Progress",
	"### Done", "The CSV.", "### In progress", "The list.", "### Blocked", "Nothing.",
	"## Decisions", "None.", "## Next steps", "List them.", "## Critical context", "None.",
}, "\n")

// compactHistory is a conversation long enough to compact at 4000
// tokens: a rule from the user, a skill, a written file, a note changed
// in the background, then a second request in the middle of its loop.
func compactHistory() []Message {
	big := strings.Repeat("a line of a long answer\n", 600)
	return []Message{
		{Role: RoleUser, Context: "now: day 1", Memory: []Note{{"m1", "Old note."}}, Content: "Round every amount to whole euros."},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c1", Name: SkillTool, Input: `{"name":"report"}`}}},
		{Role: RoleTool, ToolCallID: "c1", Content: "[loaded into /skills/report]\nRun report.sh, then check the totals."},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c2", Name: "write", Input: `{"path":"/workspace/out.csv","content":"a,b"}`}}},
		{Role: RoleTool, ToolCallID: "c2", Content: "wrote /workspace/out.csv"},
		{Role: RoleAssistant, Content: big},
		{Role: RoleUser, Notice: true, Content: "[background call-1 ended: memory update]\n{\"added\":[\"m2\"]}", MemoryChange: &MemoryChange{Delete: []string{"m1"}, Add: []Note{{"m2", "New note."}}}},
		{Role: RoleUser, Context: "now: day 2", Content: "Now list the open orders."},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c3", Name: "echo", Input: `{"text":"x"}`}}},
		{Role: RoleTool, ToolCallID: "c3", Content: "echo: x"},
	}
}

// F-LOOP-01 A2.
// F-CTX-03 1, 2, 3, 4, 5, 6, 7; F-CTX-02 1.
func TestCompaction(t *testing.T) {
	a, m := newAgent(t, Config{CompactAt: 4000}, summary, "done")
	history := compactHistory()
	var saved []string
	var events []string
	turn := Turn{
		History: history,
		Transcript: func(_ context.Context, _ int, text string) (string, error) {
			saved = append(saved, text)
			return "/workspace/.agent/history/0001.md", nil
		},
		Running: func(context.Context) []string {
			return []string{"[background job 1 is still running, with no output so far: sleep 60]"}
		},
	}
	res, err := a.Run(context.Background(), turn, func(e Event) {
		if e.Type == EventCompacting || e.Type == EventCompacted || e.Type == EventText {
			events = append(events, e.Type+e.Err)
		}
	})
	if err != nil || res.Stop != StopDone {
		t.Fatalf("stop %q, err %v", res.Stop, err)
	}
	// The summary is not streamed as the answer's text.
	if want := []string{EventCompacting, EventCompacted, EventText}; !slices.Equal(events, want) {
		t.Errorf("events %v, want %v", events, want)
	}
	marker := res.Messages[0]
	c := marker.Compaction
	// The summary call is the request as it was up to the steps the
	// marker keeps, which it leaves out (A8), with the ask after it: an
	// earlier step's request, so the provider's cache holds.
	before := a.View(Turn{History: history}).Messages
	ask := m.reqs[0].Messages
	if k := len(before) - c.Keep; c.Keep == 0 || len(ask) != k+1 ||
		!reflect.DeepEqual(ask[:k], before[:k]) || ask[k].Content != msgCompactAsk(true, false, false, true, "") {
		t.Errorf("the summary call is not the request up to the kept steps with the ask:\n%s", RenderMessages(ask))
	}
	golden(t, "compaction-ask", Render(m.reqs[0]))
	if c == nil || !marker.Notice || marker.Role != RoleUser {
		t.Fatalf("first message is not a marker: %+v", marker)
	}
	if c.Number != 1 || c.Keep != 4 || c.Summary != summary {
		t.Errorf("number %d, keep %d, summary %q", c.Number, c.Keep, c.Summary)
	}
	if !reflect.DeepEqual(c.Memory, []Note{{"m2", "New note."}}) {
		t.Errorf("memory %+v, want the changed note", c.Memory)
	}
	if !slices.Equal(c.Skills, []string{"report"}) {
		t.Errorf("skills %+v", c.Skills)
	}
	if !slices.Equal(c.Written, []string{"/workspace/out.csv"}) || len(c.Running) != 1 {
		t.Errorf("written %v, running %v", c.Written, c.Running)
	}
	if len(saved) != 1 || !strings.Contains(saved[0], "Round every amount") || len(c.Transcripts) != 1 {
		t.Errorf("transcript %q", saved)
	}
	// The next request starts from the marker.
	golden(t, "compaction", Render(m.reqs[1]))
	stored := append(slices.Clone(history), res.Messages...)
	if got := a.View(Turn{History: stored}).Messages; len(got) != 1+4+1 {
		t.Errorf("view after the marker has %d messages:\n%s", len(got), RenderMessages(got))
	}
	// A caller that sends only what the marker uses gets the same request.
	trimmed := stored[len(history)-c.Keep:]
	if !reflect.DeepEqual(a.View(Turn{History: trimmed}), a.View(Turn{History: stored})) {
		t.Error("a history trimmed to the marker's tail reads differently")
	}
}

// F-CTX-03 A1.
func TestCompactionAgain(t *testing.T) {
	// A second compaction starts from the first: its notes, skills and
	// transcripts roll forward, and it counts on.
	a, _ := newAgent(t, Config{CompactAt: 4000}, summary, "done")
	res, _, _ := run(t, a, compactHistory()...)
	stored := append(compactHistory(), res.Messages...)
	stored = append(stored, User("A third request."), Message{Role: RoleAssistant, Content: strings.Repeat("more text\n", 2000)}, User("And a fourth."))
	stored[len(compactHistory())].Compaction.Transcripts = []string{"/t/0001.md"}
	b, m := newAgent(t, Config{CompactAt: 4000}, summary, "done")
	res2, err := b.Run(context.Background(), Turn{History: stored, Transcript: func(_ context.Context, n int, _ string) (string, error) {
		return fmt.Sprintf("/t/%04d.md", n), nil
	}}, nil)
	if err != nil || len(res2.Messages) == 0 || res2.Messages[0].Compaction == nil {
		t.Fatalf("no second compaction: %v %+v", err, res2.Messages)
	}
	c := res2.Messages[0].Compaction
	if c.Number != 2 {
		t.Errorf("number %d", c.Number)
	}
	if len(c.Memory) != 1 || len(c.Skills) != 1 {
		t.Errorf("memory %+v, skills %+v", c.Memory, c.Skills)
	}
	// The marker names every transcript, so the first one's is not lost.
	if !slices.Equal(c.Transcripts, []string{"/t/0001.md", "/t/0002.md"}) || !strings.Contains(markerText(c), "/t/0001.md, /t/0002.md, the newest last") {
		t.Errorf("transcripts %v", c.Transcripts)
	}
	// The summary call saw the first marker, to update its summary.
	if !strings.Contains(RenderMessages(m.reqs[0].Messages), "<summary>") {
		t.Error("the second summary call does not show the first summary")
	}
}

// F-CTX-03 A4, E2.
func TestCompactionAsksAgain(t *testing.T) {
	// A summary without its headings is asked for once more; a second
	// that has none fails, and the turn goes on without a marker.
	a, m := newAgent(t, Config{CompactAt: 4000}, "a summary with no headings", summary, "done")
	res, _, _ := run(t, a, compactHistory()...)
	if res.Messages[0].Compaction == nil || len(m.reqs) != 3 {
		t.Fatalf("asked %d times; messages %s", len(m.reqs), roles(res.Messages))
	}
	if got := m.reqs[1].Messages; !strings.Contains(got[len(got)-1].Content, `"## Goal"`) {
		t.Errorf("the second ask: %q", got[len(got)-1].Content)
	}

	b, _ := newAgent(t, Config{CompactAt: 4000}, "no headings", "still none", "done")
	var failed []string
	res, err := b.Run(context.Background(), Turn{History: compactHistory()}, func(e Event) {
		if e.Type == EventCompacted && e.Err != "" {
			failed = append(failed, e.Err)
		}
	})
	if err != nil || res.Stop != StopDone || len(failed) != 1 || slices.ContainsFunc(res.Messages, func(m Message) bool { return m.Compaction != nil }) {
		t.Errorf("stop %q, err %v, failed %v", res.Stop, err, failed)
	}
}

// F-CTX-03 1. R-CTX-07.
func TestCompactLimit(t *testing.T) {
	for _, c := range []struct{ at, window, learned, want int }{
		{0, 0, 0, 0},
		{300000, 0, 0, 300000},
		{300000, 1000000, 0, 300000},
		{300000, 200000, 0, 160000},
		{0, 200000, 0, 160000},
		{300000, 60000, 0, 30000},
		// R-CTX-17: a window the newest marker learned caps it too.
		{300000, 0, 200000, 160000},
		{0, 0, 200000, 160000},
		{300000, 1000000, 120000, 80000},
		{300000, 100000, 200000, 60000},
	} {
		a, _ := newAgent(t, Config{CompactAt: c.at, Window: c.window}, "ok")
		h := []Message{User("hi")}
		if c.learned > 0 {
			h = append(h, Message{Role: RoleUser, Notice: true, Compaction: &Compaction{Number: 1, Summary: "s", Window: c.learned}})
		}
		if got := a.limit(h); got != c.want {
			t.Errorf("CompactAt %d, Window %d, learned %d: limit %d, want %d", c.at, c.window, c.learned, got, c.want)
		}
	}
	// Below the limit nothing changes, and the stored usage counts.
	a, m := newAgent(t, Config{CompactAt: 300000}, "ok")
	run(t, a, compactHistory()...)
	if len(m.reqs) != 1 {
		t.Errorf("%d model calls below the limit", len(m.reqs))
	}
	h := []Message{User("hi"), {Role: RoleAssistant, Content: "hello", Usage: &Usage{InputTokens: 299990, OutputTokens: 5}}, User(strings.Repeat("x", 60))}
	if n := a.estimate(h); n < 300000 {
		t.Errorf("estimate %d, want the stored usage plus the new message", n)
	}
}

// F-LOOP-01 A7.
// F-CTX-04 1, 2, A1, E2; F-CTX-03 A2.
func TestCompactNow(t *testing.T) {
	// A turn that asks for a compaction compacts a history that ends with
	// an answer, well under any limit, and ends without another model
	// call. With no limit the tail keeps its usual size, which this whole
	// history fits: then none of it is kept, as when the loop compacts.
	history := append(compactHistory(), Message{Role: RoleAssistant, Content: "SN-1000 and SN-1001 are open."})
	a, m := newAgent(t, Config{}, summary, "not called")
	var events []string
	res, err := a.Run(context.Background(), Turn{History: history, Compact: true}, func(e Event) { events = append(events, e.Type) })
	if err != nil || res.Stop != StopDone || len(m.reqs) != 1 {
		t.Fatalf("stop %q, err %v, %d model calls", res.Stop, err, len(m.reqs))
	}
	if want := []string{EventCompacting, EventCompacted, EventStep}; !slices.Equal(events, want) {
		t.Errorf("events %v, want %v", events, want)
	}
	ask := m.reqs[0].Messages
	if got := ask[len(ask)-1].Content; got != msgCompactAsk(false, true, false, false, "") {
		t.Errorf("the ask: %q", got)
	}
	if len(res.Messages) != 1 || res.Messages[0].Compaction == nil {
		t.Fatalf("messages %s", roles(res.Messages))
	}
	if c := res.Messages[0].Compaction; c.Keep != 0 || c.Summary != summary || c.Number != 1 {
		t.Errorf("keep %d, number %d", c.Keep, c.Number)
	}
	// The next turn starts from the marker.
	next := append(append(history, res.Messages...), User("And the closed ones?"))
	b, m2 := newAgent(t, Config{}, "none")
	run(t, b, next...)
	if got := RenderMessages(m2.reqs[0].Messages); !strings.Contains(got, "<summary>") || strings.Contains(got, "Round every amount") {
		t.Errorf("the next turn does not start from the marker:\n%s", got)
	}

	// A focus goes at the end of the ask.
	f, mf := newAgent(t, Config{}, summary)
	if _, err := f.Run(context.Background(), Turn{History: history, Compact: true, Focus: " the open orders "}, nil); err != nil {
		t.Fatal(err)
	}
	if got := mf.reqs[0].Messages; got[len(got)-1].Content != msgCompactAsk(false, true, false, false, "the open orders") ||
		!strings.HasSuffix(got[len(got)-1].Content, "<focus>\nthe open orders\n</focus>") {
		t.Errorf("the ask with a focus: %q", got[len(got)-1].Content)
	}

	// Nothing to compact, and a summary that fails, end the turn with an
	// error and add nothing.
	stored := append(slices.Clone(history), res.Messages...)
	if _, err := a.Run(context.Background(), Turn{History: stored, Compact: true}, nil); err == nil {
		t.Error("a history that ends with a marker was compacted again")
	}
	c, _ := newAgent(t, Config{}, "no headings", "still none")
	if res, err := c.Run(context.Background(), Turn{History: history, Compact: true}, nil); err == nil || len(res.Messages) != 0 {
		t.Errorf("a failed summary: err %v, messages %s", err, roles(res.Messages))
	}
}

// A compaction whose part replaced viewed an image asks for what each
// showed; one with none does not. Neither has a Transcript, so the ask
// does not say the text is kept.
// F-CTX-03 A3, A5.
func TestCompactAsksForImages(t *testing.T) {
	big := strings.Repeat("a line of a long answer\n", 600)
	history := []Message{
		{Role: RoleUser, Content: "What is on receipt.png?"},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "v1", Name: "view", Input: `{"path":"receipt.png"}`}}},
		{Role: RoleTool, ToolCallID: "v1", Content: "[viewed /workspace/receipt.png: 60x30]", Images: []Image{{Path: "/workspace/receipt.png", MediaType: "image/png", Width: 60, Height: 30, Data: []byte("png")}}},
		{Role: RoleAssistant, Content: big},
		{Role: RoleUser, Content: "Thanks. Now the next one."},
	}
	for _, images := range []bool{true, false} {
		h := slices.Clone(history)
		if !images {
			h = slices.Concat([]Message{h[0]}, h[3:])
		}
		a, m := newAgent(t, Config{CompactAt: 2000, Vision: true}, summary, "done")
		res, err := a.Run(context.Background(), Turn{History: h}, nil)
		if err != nil || res.Stop != StopDone {
			t.Fatalf("stop %q, err %v", res.Stop, err)
		}
		ask := m.reqs[0].Messages
		if got, want := ask[len(ask)-1].Content, msgCompactAsk(false, false, images, res.Messages[0].Compaction.Keep > 0, ""); got != want {
			t.Errorf("images %v: the ask is\n%s\nwant\n%s", images, got, want)
		}
	}
}

// Transcript gives again the text a compaction saved, from the history
// with its marker.
// F-CTX-05 2.
func TestTranscriptAgain(t *testing.T) {
	a, _ := newAgent(t, Config{CompactAt: 4000}, summary, "done", summary, "done")
	var saved []string
	turn := Turn{History: compactHistory(), Transcript: func(_ context.Context, n int, text string) (string, error) {
		saved = append(saved, text)
		return fmt.Sprintf("/workspace/.agent/history/%04d.md", n), nil
	}}
	res, err := a.Run(context.Background(), turn, nil)
	if err != nil {
		t.Fatal(err)
	}
	history := slices.Concat(turn.History, res.Messages)
	// A second compaction, with the first marker before it.
	big := strings.Repeat("another long answer\n", 600)
	history = append(history, Message{Role: RoleAssistant, Content: big}, User("And now?"))
	turn.History = history
	res, err = a.Run(context.Background(), turn, nil)
	if err != nil {
		t.Fatal(err)
	}
	history = slices.Concat(history, res.Messages)
	var again []string
	for i, m := range history {
		if m.Compaction != nil {
			again = append(again, Transcript(history, i, false))
		}
	}
	if len(saved) != 2 || !slices.Equal(again, saved) {
		t.Fatalf("again:\n%q\nsaved:\n%q", again, saved)
	}
}

// A summary call that fails adds no marker, and the turn goes on; a
// transcript that cannot be saved leaves the marker without it.
// F-CTX-03 E1, A6.
func TestCompactionFails(t *testing.T) {
	a, _ := newAgent(t, Config{CompactAt: 4000}, "error", "done")
	var failed []string
	res, err := a.Run(context.Background(), Turn{History: compactHistory()}, func(e Event) {
		if e.Type == EventCompacted && e.Err != "" {
			failed = append(failed, e.Err)
		}
	})
	if err != nil || res.Stop != StopDone || len(failed) != 1 || slices.ContainsFunc(res.Messages, func(m Message) bool { return m.Compaction != nil }) {
		t.Errorf("stop %q, err %v, failed %v, messages %s", res.Stop, err, failed, roles(res.Messages))
	}

	b, _ := newAgent(t, Config{CompactAt: 4000}, summary, "done")
	res, err = b.Run(context.Background(), Turn{History: compactHistory(), Transcript: func(context.Context, int, string) (string, error) {
		return "", errors.New("disk full")
	}}, nil)
	if err != nil || len(res.Messages) == 0 || res.Messages[0].Compaction == nil {
		t.Fatalf("no marker: %v %s", err, roles(res.Messages))
	}
	if c := res.Messages[0].Compaction; len(c.Transcripts) != 0 || strings.Contains(markerText(c), "full text") {
		t.Errorf("a transcript that was not saved is named: %v", c.Transcripts)
	}
}

// stopping is a model that stops the turn while it writes.
type stopping struct{ cancel context.CancelCauseFunc }

func (m stopping) Stream(ctx context.Context, _ Request, _ func(Delta)) (Response, error) {
	m.cancel(ErrStopped)
	return Response{}, context.Cause(ctx)
}

// A turn that compacts and is stopped while the summary is written ends
// with that stop, and adds nothing.
// F-CTX-04 E1.
func TestCompactNowStopped(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	a, err := New(Config{Instructions: "x", Model: stopping{cancel}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Run(ctx, Turn{History: compactHistory(), Compact: true}, nil)
	if err != nil || res.Stop != StopStopped || len(res.Messages) != 0 {
		t.Errorf("stop %q, err %v, messages %s", res.Stop, err, roles(res.Messages))
	}
}

// windowed refuses a request over window tokens, as a provider does one
// too long for its model's context window, and passes the rest to next.
type windowed struct {
	next    Model
	window  int
	refused int
}

func (w *windowed) Stream(ctx context.Context, req Request, delta func(Delta)) (Response, error) {
	if RequestTokens(req) > w.window {
		w.refused++
		return Response{}, fmt.Errorf("openai: 400: %w", ErrContextFull)
	}
	return w.next.Stream(ctx, req, delta)
}

// fullHistory is a conversation of large tool results, the oldest of
// which holds a fact, and a request after them.
func fullHistory() []Message {
	h := []Message{User("Check the six exports.")}
	for i := range 6 {
		id := fmt.Sprint("e", i)
		out := strings.Repeat(fmt.Sprintf("row %d of export %d\n", i, i), 200)
		if i == 0 {
			out = "the token is QX-7731\n" + out
		}
		h = append(h,
			Message{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: id, Name: "echo", Input: fmt.Sprintf(`{"text":"export %d"}`, i)}}},
			Message{Role: RoleTool, ToolCallID: id, Content: out})
	}
	return append(h, Message{Role: RoleAssistant, Content: "All six are checked."}, User("Which token did the first export have?"))
}

// A request the provider refuses as too long is compacted, from a copy
// with the oldest results cleared until the summary request fits, and the
// step is asked again; the saved text keeps every result whole, and the
// marker keeps the window it learned for the next turns.
// F-LOOP-01 A8. F-CTX-03 A7. R-CTX-17.
func TestContextFullCompacts(t *testing.T) {
	for _, c := range []struct {
		name    string
		share   int // of the refused request's size, the window
		refused int // requests refused: the step's, then the summary's
	}{
		{"first cut fits", 70, 1},
		{"second cut fits", 45, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := &scripted{steps: []string{summary, "QX-7731"}}
			w := &windowed{next: m}
			a, err := New(Config{Model: w, Instructions: "You are a test agent.", Tools: []Tool{echoTool()}})
			if err != nil {
				t.Fatal(err)
			}
			history := fullHistory()
			size := a.estimate(history)
			w.window = size * c.share / 100
			var saved string
			res, err := a.Run(context.Background(), Turn{History: history, Transcript: func(_ context.Context, _ int, text string) (string, error) {
				saved = text
				return "/workspace/.agent/history/0001.md", nil
			}}, nil)
			if err != nil || res.Stop != StopDone || roles(res.Messages) != "user,assistant" || res.Messages[1].Content != "QX-7731" {
				t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
			}
			if w.refused != c.refused {
				t.Errorf("%d requests refused, want %d", w.refused, c.refused)
			}
			mk := res.Messages[0].Compaction
			if mk == nil || mk.Window != size || mk.Tokens != size {
				t.Fatalf("marker %+v, want window and tokens %d", mk, size)
			}
			// The summary request had the oldest results cleared, the
			// fact's first.
			ask := RenderMessages(m.reqs[0].Messages)
			if !strings.Contains(ask, msgCleared(true)) || strings.Contains(ask, "QX-7731") {
				t.Errorf("the summary request is not cut from the oldest:\n%.2000s", ask)
			}
			if !strings.Contains(saved, "the token is QX-7731") || strings.Contains(saved, msgCleared(true)) {
				t.Errorf("the saved text is not whole")
			}
			// The next turn compacts below the window it learned.
			next := slices.Concat(history, res.Messages, []Message{User("thanks")})
			if got, want := a.limit(next), capLimit(0, size); got != want || want >= size {
				t.Errorf("next limit %d, want %d", got, want)
			}
		})
	}
}

// After a compaction in the middle of a turn, the kept steps' usage, from
// requests before it, does not count toward the next request's size, so
// the turn can compact again when it grows.
// F-CTX-02 A5. R-LOOP-06.
func TestKeptUsageNotCounted(t *testing.T) {
	a, _ := newAgent(t, Config{CompactAt: 4000}, summary, "done")
	history := compactHistory()
	for i := range history {
		if history[i].Role == RoleAssistant {
			history[i].Usage = &Usage{InputTokens: 50000} // what each call counted before the compaction
		}
	}
	res, err := a.Run(context.Background(), Turn{History: history}, nil)
	if err != nil || res.Stop != StopDone {
		t.Fatalf("stop %q, err %v", res.Stop, err)
	}
	after := slices.Concat(history, res.Messages[:1])
	if got := a.estimate(after); got >= 4000 {
		t.Errorf("estimate right after the compaction %d, want it below the limit", got)
	}
}

// A compaction's span says whether the model was in the middle of its
// work: the history ended with tool results, not with a user's message.
// F-CTX-03 1.
func TestCompactMidTurnSpan(t *testing.T) {
	for _, tc := range []struct {
		name    string
		history []Message
		want    bool
	}{
		{"mid turn", compactHistory(), true},
		{"at a user message", compactHistory()[:8], false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := telemetrytest.Record(t)
			a, _ := newAgent(t, Config{CompactAt: 4000}, summary, "done")
			if _, err := a.Run(context.Background(), Turn{History: tc.history}, nil); err != nil {
				t.Fatal(err)
			}
			span := telemetrytest.Find(t, rec, "compact")
			got, found := false, false
			for _, kv := range span.Attributes() {
				if kv.Key == telemetry.CompactMidTurn {
					got, found = kv.Value.AsBool(), true
				}
			}
			if !found || got != tc.want {
				t.Errorf("den.compact.mid_turn %v (set %v), want %v", got, found, tc.want)
			}
		})
	}
}
