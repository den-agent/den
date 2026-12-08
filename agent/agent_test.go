package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
)

// scripted is a fake Model. Call n answers with steps[n], and the last step
// repeats once the list runs out. A step is plain text, a tool call
// ("tool:name:input"), "error", "cut:text" (a truncated answer) or ""
// (an empty answer).
type scripted struct {
	mu    sync.Mutex
	steps []string
	reqs  []Request
}

func (m *scripted) Stream(_ context.Context, req Request, delta func(Delta)) (Response, error) {
	m.mu.Lock()
	n := len(m.reqs)
	m.reqs = append(m.reqs, req)
	m.mu.Unlock()
	step := m.steps[min(n, len(m.steps)-1)]
	switch {
	case step == "full":
		return Response{}, fmt.Errorf("openai: 400: %w", ErrContextFull)
	case step == "budget":
		return Response{}, fmt.Errorf("openai: 402: %w", ErrBudgetSpent)
	case step == "limited": // the gateway's rate limit, which asks for a short wait
		return Response{}, &RateLimitError{RetryAfter: 10 * time.Millisecond, Err: errors.New("openai: 429: rate limit")}
	case step == "error":
		delta(Delta{Text: "partial"})
		return Response{}, errors.New("model down")
	case strings.HasPrefix(step, "tool:"):
		var calls []ToolCall
		for i, line := range strings.Split(step, "\n") {
			p := strings.SplitN(line, ":", 3)
			calls = append(calls, ToolCall{ID: fmt.Sprint("c", n, "-", i), Name: p[1], Input: p[2]})
		}
		return Response{Message: Message{ToolCalls: calls}, Usage: Usage{InputTokens: 10}}, nil
	case strings.HasPrefix(step, "cutcall:"): // a tool call whose input the limit cut
		p := strings.SplitN(step, ":", 3)
		return Response{Message: Message{ToolCalls: []ToolCall{{ID: fmt.Sprint("c", n), Name: p[1], Input: p[2]}}}, Usage: Usage{OutputTokens: 50}, Truncated: true}, nil
	case strings.HasPrefix(step, "cut:"):
		return Response{Message: Message{Content: step[4:]}, Truncated: true}, nil
	default:
		delta(Delta{Text: step})
		return Response{Message: Message{Content: step}, Usage: Usage{InputTokens: 5}}, nil
	}
}

type echoInput struct {
	Text string `json:"text"`
}

func echoTool() Tool {
	t := NewTool("echo", "Echo text back.", func(_ context.Context, in echoInput) (string, error) {
		switch in.Text {
		case "panic":
			panic("boom")
		case "db":
			return "", errors.New(`get order: dial postgres://shop:hunter22@db:5432/shop: connection refused`)
		case "big":
			return strings.Repeat("x", 100), nil
		case "empty":
			return "  ", nil
		default:
		}
		return "echo: " + in.Text, nil
	})
	return t
}

func newAgent(t *testing.T, cfg Config, steps ...string) (*Agent, *scripted) {
	t.Helper()
	m := &scripted{steps: steps}
	cfg.Model = m
	if cfg.Instructions == "" {
		cfg.Instructions = "You are a test agent."
	}
	if cfg.Tools == nil {
		cfg.Tools = []Tool{echoTool()}
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a, m
}

func run(t *testing.T, a *Agent, history ...Message) (Result, []Event, error) {
	t.Helper()
	var events []Event
	res, err := a.Run(context.Background(), Turn{History: history}, func(e Event) { events = append(events, e) })
	return res, events, err
}

func roles(msgs []Message) string {
	r := make([]string, 0, len(msgs))
	for _, m := range msgs {
		r = append(r, string(m.Role))
	}
	return strings.Join(r, ",")
}

// F-LOOP-01, F-LOOP-02.
func TestToolThenAnswer(t *testing.T) {
	a, m := newAgent(t, Config{}, `tool:echo:{"text":"hi"}`, "done")
	history := make([]Message, 1, 10) // spare capacity that Run must not write into
	history[0] = User("say hi")

	var types []string
	res, err := a.Run(context.Background(), Turn{History: history}, func(e Event) { types = append(types, e.Type) })
	if err != nil {
		t.Fatal(err)
	}
	if got := roles(res.Messages); got != "assistant,tool,assistant" {
		t.Fatalf("messages: %s", got)
	}
	if got := strings.Join(types, " "); got != "tool_call tool_result step text step" {
		t.Fatalf("events: %s", got)
	}
	if res.Stop != StopDone || res.Usage.InputTokens != 15 {
		t.Fatalf("stop %q usage %+v", res.Stop, res.Usage)
	}
	if history[:2][1].Role != "" {
		t.Fatal("Run wrote into the caller's history")
	}
	if got := roles(m.reqs[1].Messages); got != "user,assistant,tool" {
		t.Fatalf("second call saw %s", got)
	}
}

// What the model sees for each possible outcome of a tool call.
// F-LOOP-02 A1, E2, E3, E4, E5.
func TestToolResults(t *testing.T) {
	cases := []struct {
		call, model, detail string
		isErr               bool
	}{
		{`echo:{"text":"db"}`, "get order: dial postgres://shop:REDACTED@db:5432/shop: connection refused", "", true},
		{`echo:{"text":"panic"}`, "panic: boom", "panic: boom\n", true},
		{`echo:{"text":"big"}`, strings.Repeat("x", 100), "", false},
		{`echo:{"text":"empty"}`, "ok", "", false},
		{`echo:{"text":1}`, `invalid input for echo: field "text": got number, want string`, "", true},
		{`echo:{}`, `invalid input for echo: missing property 'text'`, "", true},
		{`echo:{"text":"a","x":1}`, `invalid input for echo: additional properties 'x' not allowed`, "", true},
		{`echo:[1]`, "invalid input for echo: it must be a JSON object", "", true},
		{`nope:{}`, `unknown tool "nope"; available tools: echo`, "", true},
	}
	for _, c := range cases {
		a, _ := newAgent(t, Config{}, "tool:"+c.call, "ok")
		res, events, err := run(t, a, User("go"))
		if err != nil {
			t.Fatal(err)
		}
		r := res.Messages[1]
		if r.Content != c.model || r.IsError != c.isErr {
			t.Errorf("%s: model read %q (error %v)", c.call, r.Content, r.IsError)
		}
		if ev := events[1]; ev.Output != c.model || !strings.HasPrefix(ev.Err, c.detail) || (c.detail == "") != (ev.Err == "") {
			t.Errorf("%s: event %+v", c.call, ev)
		}
	}
}

// F-LOOP-01 A6, E10.
func TestLoopStops(t *testing.T) {
	a, _ := newAgent(t, Config{}, `tool:echo:{"text":"same"}`)
	res, _, err := run(t, a, User("go"))
	if err != nil || res.Stop != StopLoop || roles(res.Messages) != "assistant,tool,assistant,tool,assistant,tool" {
		t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
	}
	// The same call with something new after each, a job's or a
	// subagent's notice, is not a loop: the model waits for it.
	a, _ = newAgent(t, Config{}, `tool:echo:{"text":"same"}`, `tool:echo:{"text":"same"}`, `tool:echo:{"text":"same"}`, `tool:echo:{"text":"same"}`, "done")
	n := 0
	notices := func(context.Context, bool) ([]Message, bool) {
		n++
		if n > 1 && n < 6 {
			return []Message{{Role: RoleUser, Notice: true, Content: "[a job ended]"}}, false
		}
		return nil, false
	}
	if res, err := a.Run(t.Context(), Turn{History: []Message{User("go")}, Between: notices}, nil); err != nil || res.Stop != StopDone {
		t.Fatalf("err %v stop %q", err, res.Stop)
	}
	// Calls that keep changing are not a loop.
	a, _ = newAgent(t, Config{}, `tool:echo:{"text":"a"}`, `tool:echo:{"text":"b"}`, `tool:echo:{"text":"a"}`, `tool:echo:{"text":"b"}`, "done")
	if res, _, _ := run(t, a, User("go")); res.Stop != StopDone {
		t.Fatalf("stop %q", res.Stop)
	}
}

// F-LOOP-01 E1, E2.
func TestContextEnds(t *testing.T) {
	for _, c := range []struct {
		name string
		ctx  func() (context.Context, context.CancelFunc)
		stop string
	}{
		{"deadline", func() (context.Context, context.CancelFunc) { return context.WithTimeout(context.Background(), -1) }, StopDeadline},
		{"cancel", func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return ctx, cancel
		}, StopCancelled},
	} {
		ctx, cancel := c.ctx()
		a, _ := newAgent(t, Config{}, "ok")
		res, err := a.Run(ctx, Turn{History: []Message{User("q")}}, nil)
		cancel()
		if err != nil || res.Stop != c.stop || len(res.Messages) != 0 {
			t.Errorf("%s: err %v stop %q %+v", c.name, err, res.Stop, res.Messages)
		}
	}

	// A tool that cancels the context: its step is kept, then the turn
	// stops.
	ctx, cancel := context.WithCancel(context.Background())
	stopper := NewTool("stop", "Stop.", func(context.Context, struct{}) (string, error) { cancel(); return "stopped", nil })
	a, _ := newAgent(t, Config{Tools: []Tool{stopper}}, `tool:stop:{}`, "never")
	res, err := a.Run(ctx, Turn{History: []Message{User("q")}}, nil)
	if err != nil || res.Stop != StopCancelled || roles(res.Messages) != "assistant,tool" {
		t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
	}
}

// Between adds a steer after a step's tools finish, and a later pause ends
// the turn at that point. Running again on the stored history resumes it.
// F-LOOP-01 E4.
func TestPauseSteerResume(t *testing.T) {
	a, m := newAgent(t, Config{}, `tool:echo:{"text":"a"}`, `tool:echo:{"text":"b"}`, "done")
	calls := 0
	between := func(context.Context, bool) ([]Message, bool) {
		calls++
		switch calls {
		case 2: // after the first step
			return []Message{User("only shipped ones")}, false
		case 3: // after the second step
			return nil, true
		}
		return nil, false
	}
	var events []Event
	res, err := a.Run(context.Background(), Turn{History: []Message{User("q")}, Between: between}, func(e Event) { events = append(events, e) })
	if err != nil || res.Stop != StopPaused || roles(res.Messages) != "assistant,tool,user,assistant,tool" {
		t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
	}
	if got := roles(m.reqs[1].Messages); got != "user,assistant,tool,user" {
		t.Fatalf("second call saw %s", got)
	}
	steps := 0
	for _, e := range events {
		if e.Type == EventStep {
			steps++
		}
	}
	if steps != 3 {
		t.Fatalf("%d step events; want the two steps and the steer", steps)
	}
	// Resume: the history ends with tool results and has no new message.
	res, _, err = run(t, a, append([]Message{User("q")}, res.Messages...)...)
	if err != nil || res.Stop != StopDone || roles(res.Messages) != "assistant" {
		t.Fatalf("resume: err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
	}
}

// A turn may start from the model's answer when Between adds a message
// before the first model call, and fails when it adds none.
// F-LOOP-01 A1, E12.
func TestStartAfterAnswer(t *testing.T) {
	a, m := newAgent(t, Config{}, "Refunded.")
	history := []Message{User("q"), {Role: RoleAssistant, Content: "It waits for approval."}}
	note := func(context.Context, bool) ([]Message, bool) {
		return []Message{{Role: RoleUser, Content: "[approved]", Notice: true}}, false
	}
	res, err := a.Run(context.Background(), Turn{History: history, Between: once(note)}, nil)
	if err != nil || res.Stop != StopDone || roles(res.Messages) != "user,assistant" || roles(m.reqs[0].Messages) != "user,assistant,user" {
		t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
	}
	nothing := func(context.Context, bool) ([]Message, bool) { return nil, false }
	if _, err := a.Run(context.Background(), Turn{History: history, Between: nothing}, nil); err == nil {
		t.Fatal("a turn from an answer with nothing after it ran")
	}
	if _, err := a.Run(context.Background(), Turn{History: history}, nil); err == nil {
		t.Fatal("a turn from an answer with no Between ran")
	}
}

// once returns what f returns on the first call, and nothing after.
func once(f func(context.Context, bool) ([]Message, bool)) func(context.Context, bool) ([]Message, bool) {
	done := false
	return func(ctx context.Context, answered bool) ([]Message, bool) {
		if done {
			return nil, false
		}
		done = true
		return f(ctx, answered)
	}
}

// A context cancelled with ErrStopped ends the turn as stopped.
// F-LOOP-01 E3; F-LOOP-02 E1.
func TestStopped(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	stopper := NewTool("stop", "Stop.", func(context.Context, struct{}) (string, error) { cancel(ErrStopped); return "stopped", nil })
	a, _ := newAgent(t, Config{Tools: []Tool{stopper}}, `tool:stop:{}`, "never")
	res, err := a.Run(ctx, Turn{History: []Message{User("q")}}, nil)
	if err != nil || res.Stop != StopStopped || roles(res.Messages) != "assistant,tool" {
		t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
	}

	// The calls of the step after the one that stopped it are not run, and
	// their results say so.
	ctx2, cancel2 := context.WithCancelCause(context.Background())
	defer cancel2(nil)
	ran := 0
	stopper = NewTool("stop", "Stop.", func(context.Context, struct{}) (string, error) { cancel2(ErrStopped); return "stopped", nil })
	counter := NewTool("count", "Count.", func(context.Context, struct{}) (string, error) { ran++; return "counted", nil })
	a, _ = newAgent(t, Config{Tools: []Tool{stopper, counter}}, "tool:count:{}\ntool:stop:{}\ntool:count:{}\ntool:count:{}", "never") //nolint:dupword // the calls after the stop
	res, err = a.Run(ctx2, Turn{History: []Message{User("q")}}, nil)
	if err != nil || res.Stop != StopStopped || roles(res.Messages) != "assistant,tool,tool,tool,tool" || ran != 1 {
		t.Fatalf("err %v stop %q messages %s, ran %d", err, res.Stop, roles(res.Messages), ran)
	}
	for _, m := range res.Messages[3:] {
		if m.Content != "[not run: the user stopped the turn]" || !m.IsError {
			t.Fatalf("result of a call after the stop: %+v", m)
		}
	}
}

// A request the provider refuses as too long is compacted once; when the
// summary cannot be had either, however much it is cut, the turn ends.
// F-LOOP-01 E5. F-CTX-03 A7.
func TestContextFull(t *testing.T) {
	a, m := newAgent(t, Config{}, `tool:echo:{"text":"a"}`, "full")
	res, events, err := run(t, a, User("go"))
	if err != nil || res.Stop != StopContextFull || roles(res.Messages) != "assistant,tool" {
		t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
	}
	types := make([]string, 0, 3)
	for _, e := range events[len(events)-3:] {
		types = append(types, e.Type)
	}
	if want := []string{EventStepFailed, EventCompacting, EventCompacted}; !slices.Equal(types, want) || events[len(events)-1].Err == "" {
		t.Errorf("events %v, want %v with an error", types, want)
	}
	if len(m.reqs) != 2+len(fitShares) {
		t.Errorf("%d model calls, want the step, the refused one and a summary for each cut", len(m.reqs))
	}
}

// R-CTX-14.
func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		"GET https://s3.local/b/k?X-Amz-Signature=abc&X-Amz-Credential=def: 403": "GET https://s3.local/b/k?REDACTED: 403",
		"dial postgres://app:s3cret@db:5432/x?sslmode=disable":                   "dial postgres://app:REDACTED@db:5432/x?REDACTED",
		`auth failed: token=eyJhbGciOiJIUzI1NiJ9.e30.x`:                          `auth failed: token=REDACTED`,
		`Authorization: Bearer abcdefghijklmnop`:                                 `Authorization: Bearer REDACTED`,
		`{"password": "correct-horse-battery"}`:                                  `{"password": "REDACTED"}`,
		"order SN-1001 not found":                                                "order SN-1001 not found",
		"open /workspace/a.go: no such file or directory":                        "open /workspace/a.go: no such file or directory",
		"pq: password authentication failed for user app":                        "pq: password authentication failed for user app",
		"invalid token signature":                                                "invalid token signature",
		"invalid token eyJhbGciOiJIUzI1NiJ9":                                     "invalid token REDACTED",
	} {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q)\n got  %q\n want %q", in, got, want)
		}
	}
}

// R-CTX-13.
func TestExcerpt(t *testing.T) {
	lines := make([]string, 0, 100)
	for i := range 100 {
		lines = append(lines, fmt.Sprint("line ", i))
	}
	all := strings.Join(lines, "\n") + "\n"
	head, tail, cut := Excerpt(all, "")
	if !strings.HasPrefix(head, "line 0\n") || !strings.HasSuffix(head, "line 19\n") || strings.Count(head, "\n") != 20 {
		t.Errorf("head %q", head)
	}
	if !strings.HasPrefix(tail, "line 80\n") || !strings.HasSuffix(tail, "line 99") || cut {
		t.Errorf("tail %q", tail)
	}
	one := strings.Repeat("é", 2000) // one long line, two bytes per rune
	head, tail, cut = Excerpt(one, "")
	if len(head) > excerptBytes || strings.HasSuffix(head, "\n") || !cut || !strings.HasPrefix(tail, "é") || !utf8.ValidString(head+tail) {
		t.Errorf("long line: head %d bytes, tail %d bytes", len(head), len(tail))
	}
}

// F-LOOP-01 E7.
func TestModelFailure(t *testing.T) {
	a, _ := newAgent(t, Config{}, `tool:echo:{"text":"hi"}`, "error")
	res, events, err := run(t, a, User("go"))
	if err == nil || roles(res.Messages) != "assistant,tool" {
		t.Fatalf("err %v, messages %s", err, roles(res.Messages))
	}
	if last := events[len(events)-1]; last.Type != EventStepFailed || last.Err != "model down" {
		t.Fatalf("last event: %+v", last)
	}
}

// F-LOOP-01 A4, E8, E9.
func TestTruncatedAnswer(t *testing.T) {
	a, _ := newAgent(t, Config{}, "cut:half an ans")
	res, _, err := run(t, a, User("q"))
	if err != nil || res.Stop != StopLength || res.Messages[0].Content != "half an ans" {
		t.Fatalf("err %v stop %q %+v", err, res.Stop, res.Messages)
	}

	// An answer the limit cut before any text is not stored: it counts as
	// a cut, and the model is asked again.
	a, _ = newAgent(t, Config{}, "cut:", "done")
	res, events, err := run(t, a, User("q"))
	if err != nil || res.Stop != StopDone || roles(res.Messages) != "assistant" || events[0].Type != EventStepFailed {
		t.Fatalf("empty: err %v stop %q %+v %+v", err, res.Stop, res.Messages, events)
	}

	// The third cut in a row of either kind ends the turn.
	a, _ = newAgent(t, Config{}, `cutcall:echo:{"text":"aa`, "cut:", "cut:", "never")
	res, events, err = run(t, a, User("q"))
	if err != nil || res.Stop != StopLength || roles(res.Messages) != "assistant,tool" || events[len(events)-1].Type != EventStepFailed {
		t.Fatalf("three empty: err %v stop %q %+v %+v", err, res.Stop, res.Messages, events)
	}
}

// A tool call the output limit cut is not run: its input is stored as {},
// its result says why, and the turn goes on. A third one in a row ends
// the turn.
// F-LOOP-01 A3, E9.
func TestCutCall(t *testing.T) {
	a, _ := newAgent(t, Config{}, `cutcall:echo:{"text":"aaaa`, `tool:echo:{"text":"a"}`, "done")
	res, _, err := run(t, a, User("q"))
	if err != nil || res.Stop != StopDone || roles(res.Messages) != "assistant,tool,assistant,tool,assistant" {
		t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
	}
	call, result := res.Messages[0].ToolCalls[0], res.Messages[1]
	want := "[not run: your reply hit the output token limit (50 tokens for a whole reply) in the middle of this call, so its input was cut off and dropped. Make the call smaller: split what it writes over several calls, each well under the limit.]"
	if call.Input != "{}" || result.Content != want || !result.IsError {
		t.Fatalf("call %+v result %+v", call, result)
	}

	// A cut after a whole call goes on; a third one in a row ends the turn.
	a, _ = newAgent(t, Config{}, `cutcall:echo:{"text":"aaaa`, `tool:echo:{"text":"a"}`, `cutcall:echo:{"text":"bb`, `cutcall:echo:{"text":"cc`, `cutcall:echo:{"text":"dd`, "never")
	res, _, err = run(t, a, User("q"))
	if err != nil || res.Stop != StopLength || roles(res.Messages) != "assistant,tool,assistant,tool,assistant,tool,assistant,tool,assistant,tool" {
		t.Fatalf("third cut: err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
	}

	// A gateway that holds a call's input until it is whole sends none:
	// the result is the same.
	a, _ = newAgent(t, Config{}, `cutcall:echo:`, "done")
	res, _, _ = run(t, a, User("q"))
	if got := res.Messages[1].Content; got != want {
		t.Fatalf("empty cut call: %q", got)
	}

	// A call that is whole when the limit hits runs.
	a, _ = newAgent(t, Config{}, `cutcall:echo:{"text":"a"}`, "done")
	res, _, err = run(t, a, User("q"))
	if err != nil || res.Stop != StopDone || res.Messages[1].Content != "echo: a" {
		t.Fatalf("whole call: err %v stop %q %+v", err, res.Stop, res.Messages)
	}
}

// The caller stores each turn as JSON and sends the whole history back on
// the next turn.
func TestStatelessContinuation(t *testing.T) {
	a, m := newAgent(t, Config{}, `tool:echo:{"text":"a"}`, "first", "second")
	history := []Message{User("one")}
	res, _, err := run(t, a, history...)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := json.Marshal(append(history, res.Messages...))
	var loaded []Message
	if err := json.Unmarshal(stored, &loaded); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(t, a, append(loaded, User("two"))...); err != nil {
		t.Fatal(err)
	}
	if got := roles(m.reqs[2].Messages); got != "user,assistant,tool,assistant,user" {
		t.Fatalf("third call saw: %s", got)
	}
}

// F-LOOP-01 E11.
func TestBadHistory(t *testing.T) {
	a, _ := newAgent(t, Config{}, "ok")
	for _, h := range [][]Message{nil, {User("q"), {Role: RoleAssistant, Content: "a"}}} {
		if _, _, err := run(t, a, h...); err == nil {
			t.Errorf("history %v: want error", h)
		}
	}
}

func TestConcurrentTurns(t *testing.T) {
	a, _ := newAgent(t, Config{}, `tool:echo:{"text":"x"}`, "ok")
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if _, err := a.Run(context.Background(), Turn{History: []Message{User(strconv.Itoa(i))}}, nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestConfig(t *testing.T) {
	m := &scripted{steps: []string{"ok"}}
	for name, cfg := range map[string]Config{
		"no model":        {Instructions: "x"},
		"no instructions": {Model: m},
		"duplicate tool":  {Model: m, Instructions: "x", Tools: []Tool{echoTool(), echoTool()}},
		"bad schema":      {Model: m, Instructions: "x", Tools: []Tool{{Name: "t", Run: echoTool().Run, Schema: []byte("{")}}},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	a, _ := New(Config{Model: m, Instructions: "  Only this.  "})
	if a.View(Turn{History: []Message{User("q")}}).System != "Only this." {
		t.Error("a tool-less agent's prompt should be the instructions alone")
	}
}

type sortOrder string

// F-LOOP-02 E3. R-CTX-15.
func TestSchema(t *testing.T) {
	type Paging struct {
		Page int `json:"page,omitempty"`
	}
	type in struct {
		Query  string            `json:"query" jsonschema:"What to look for"`
		Sort   sortOrder         `json:"sort"`
		Paging                   //nolint:embeddedstructfieldcheck // in the middle, to test that its fields keep their place
		Tags   []string          `json:"tags,omitempty"`
		Meta   map[string]int    `json:"meta,omitempty"`
		Skip   string            `json:"-"`
		Next   *struct{ ID int } `json:"next,omitempty"`
		Limit  int               `json:"limit,omitempty"`
	}
	opts := &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[sortOrder](): {Type: "string", Enum: []any{"new", "old"}},
	}}
	tool := NewToolWith(opts, "t", "", func(context.Context, in) (string, error) { return "", nil })
	a, err := New(Config{Model: &scripted{}, Instructions: "x", Tools: []Tool{tool}})
	if err != nil {
		t.Fatal(err)
	}

	// Properties keep the field order, since the model reads the schema
	// from top to bottom.
	var order []string
	for f := range strings.SplitSeq(string(tool.Schema), `":{`) {
		if _, after, ok := strings.CutLast(f, `"`); ok {
			order = append(order, after)
		}
	}
	if got := strings.Join(order, ","); !strings.Contains(got, "query,sort,page,tags,") {
		t.Fatalf("property order %s in %s", got, tool.Schema)
	}

	for input, want := range map[string]string{
		`{"query":"a","sort":"new"}`:                  "",
		`{"sort":"new"}`:                              `missing property 'query'`,
		`{"query":"a","sort":"mid"}`:                  `field "sort": value must be one of 'new', 'old'`,
		`{"query":"a","sort":"new","page":1.5}`:       `field "page": got number, want integer`,
		`{"query":"a","sort":"new","tags":["x",2]}`:   `field "tags[1]": got number, want string`,
		`{"query":"a","sort":"new","meta":{"k":"v"}}`: `field "meta.k": got string, want integer`,
		`{"query":"a","sort":"new","next":{}}`:        `field "next": missing property 'ID'`,
		`{"query":"a","sort":"new","limt":5}`:         `additional properties 'limt' not allowed`,
		`{"sort":"new","x":0}`:                        `additional properties 'x' not allowed; missing property 'query'`,
		`{"query":1,"sort":"mid","x":0}`:              `field "query": got number, want string; field "sort": value must be one of 'new', 'old'; additional properties 'x' not allowed`,
		`not json`:                                    msgNotJSONObject,
		`[1]`:                                         msgNotJSONObject,
	} {
		if got := check(a.schemas["t"], input); got != want {
			t.Errorf("%s:\n got  %q\n want %q", input, got, want)
		}
	}
}

// A steer that arrives while the model is writing its answer is not lost.
// The turn continues with it, and ends once the model answers and no steer
// is waiting.
// F-LOOP-01 A5.
func TestSteerDuringAnswer(t *testing.T) {
	a, m := newAgent(t, Config{}, "first answer", "second answer")
	var answered []bool
	between := func(_ context.Context, done bool) ([]Message, bool) {
		answered = append(answered, done)
		if done && len(answered) == 2 {
			return []Message{User("also the refunds")}, false
		}
		return nil, false
	}
	res, err := a.Run(context.Background(), Turn{History: []Message{User("q")}, Between: between}, nil)
	if err != nil || res.Stop != StopDone || roles(res.Messages) != "assistant,user,assistant" || res.Messages[2].Content != "second answer" {
		t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
	}
	if fmt.Sprint(answered) != "[false true false true]" || len(m.reqs) != 2 {
		t.Fatalf("between calls %v, %d model calls", answered, len(m.reqs))
	}
}

// A spent budget ends the turn with StopBudget, not an error.
// F-LOOP-01 E6.
func TestBudgetSpent(t *testing.T) {
	a, _ := newAgent(t, Config{}, "budget")
	res, err := a.Run(context.Background(), Turn{History: []Message{User("q")}}, nil)
	if err != nil || res.Stop != StopBudget {
		t.Fatalf("err %v stop %q", err, res.Stop)
	}
}

// A rate limit is waited out and the step asked again, with a rate_limit
// event and no step_failed; after maxRateWaits waits the turn ends with
// StopRateLimit, and a stop ends a wait at once.
// F-LOOP-01 A9, E13.
func TestRateLimit(t *testing.T) {
	a, m := newAgent(t, Config{}, "limited", "limited", "done")
	var types []string
	res, err := a.Run(context.Background(), Turn{History: []Message{User("q")}}, func(e Event) {
		types = append(types, e.Type)
		if e.Type == EventRateLimit {
			if _, perr := time.Parse(time.RFC3339, e.Until); perr != nil || e.Err == "" {
				t.Errorf("rate_limit event: %+v", e)
			}
		}
	})
	if err != nil || res.Stop != StopDone || len(m.reqs) != 3 {
		t.Fatalf("err %v stop %q, %d calls", err, res.Stop, len(m.reqs))
	}
	if slices.Contains(types, EventStepFailed) || strings.Count(strings.Join(types, " "), EventRateLimit) != 2 {
		t.Fatalf("events %v", types)
	}

	a, m = newAgent(t, Config{}, "limited")
	res, err = a.Run(context.Background(), Turn{History: []Message{User("q")}}, nil)
	if err != nil || res.Stop != StopRateLimit || len(m.reqs) != maxRateWaits+1 {
		t.Fatalf("err %v stop %q, %d calls", err, res.Stop, len(m.reqs))
	}

	a, err = New(Config{Model: modelFunc(func(_ context.Context, _ Request, _ func(Delta)) (Response, error) {
		return Response{}, &RateLimitError{RetryAfter: time.Hour, Err: errors.New("openai: 429")}
	}), Instructions: "sys"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	time.AfterFunc(50*time.Millisecond, func() { cancel(ErrStopped) })
	start := time.Now()
	res, err = a.Run(ctx, Turn{History: []Message{User("q")}}, nil)
	if err != nil || res.Stop != StopStopped || time.Since(start) > 5*time.Second {
		t.Fatalf("err %v stop %q after %v", err, res.Stop, time.Since(start))
	}
}

// modelFunc is a Model made of one function.
type modelFunc func(ctx context.Context, req Request, delta func(Delta)) (Response, error)

func (f modelFunc) Stream(ctx context.Context, req Request, delta func(Delta)) (Response, error) {
	return f(ctx, req, delta)
}

// Prepare repairs the input before the schema sees it; the history keeps
// what the model sent.
// F-LOOP-02.
func TestPrepare(t *testing.T) {
	tool := echoTool()
	tool.Prepare = func(in string) string { return strings.Replace(in, `"txt"`, `"text"`, 1) }
	a, _ := newAgent(t, Config{Tools: []Tool{tool}}, `tool:echo:{"txt":"hi"}`, "done")
	res, err := a.Run(context.Background(), Turn{History: []Message{User("go")}}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Messages[1].Content; got != "echo: hi" {
		t.Fatalf("tool result %q", got)
	}
	if got := res.Messages[0].ToolCalls[0].Input; got != `{"txt":"hi"}` {
		t.Fatalf("history input %q", got)
	}
}

// After an answer, Between may wait for work that goes on, such as a
// job. What it then returns wakes the model; a pause with it ends the
// turn there; and if the turn ends while it waits, the stop says why.
// F-LOOP-01 A5, E4.
func TestBetweenWaitsAfterAnswer(t *testing.T) {
	notice := Message{Role: RoleUser, Content: "[background job 1 ended]", Notice: true}
	t.Run("wakes", func(t *testing.T) {
		a, _ := newAgent(t, Config{}, "waiting", "done")
		n := 0
		between := func(_ context.Context, answered bool) ([]Message, bool) {
			if answered {
				n++
				if n == 1 {
					return []Message{notice}, false
				}
			}
			return nil, false
		}
		res, err := a.Run(context.Background(), Turn{History: []Message{User("q")}, Between: between}, nil)
		if err != nil || res.Stop != StopDone || roles(res.Messages) != "assistant,user,assistant" || !res.Messages[1].Notice {
			t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
		}
	})
	t.Run("paused", func(t *testing.T) {
		a, _ := newAgent(t, Config{}, "waiting", "never")
		between := func(_ context.Context, answered bool) ([]Message, bool) {
			if answered {
				return []Message{notice}, true
			}
			return nil, false
		}
		res, err := a.Run(context.Background(), Turn{History: []Message{User("q")}, Between: between}, nil)
		if err != nil || res.Stop != StopPaused || roles(res.Messages) != "assistant,user" {
			t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
		}
	})
	t.Run("deadline", func(t *testing.T) {
		a, _ := newAgent(t, Config{}, "waiting")
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		between := func(ctx context.Context, answered bool) ([]Message, bool) {
			if answered {
				<-ctx.Done()
			}
			return nil, false
		}
		res, err := a.Run(ctx, Turn{History: []Message{User("q")}, Between: between}, nil)
		if err != nil || res.Stop != StopDeadline || roles(res.Messages) != "assistant" {
			t.Fatalf("err %v stop %q messages %s", err, res.Stop, roles(res.Messages))
		}
	})
}

// A tool's images go on its result for a model that sees them; for one
// that does not, adding one fails, and an image already in the history
// reaches the model as a line.
// F-CTX-02 A3.
func TestImages(t *testing.T) {
	img := Image{Path: "/workspace/a.png", MediaType: "image/png", Width: 4, Height: 3, Data: []byte("png")}
	look := NewTool("look", "Look.", func(ctx context.Context, _ struct{}) (string, error) {
		if err := AddImage(ctx, img); err != nil {
			return "", err
		}
		return "", nil
	})
	a, m := newAgent(t, Config{Tools: []Tool{look}, Vision: true}, "tool:look:{}", "a picture")
	res, _, err := run(t, a, User("look"))
	if err != nil || len(res.Messages) != 3 {
		t.Fatal(err, res.Messages)
	}
	if got := res.Messages[1]; len(got.Images) != 1 || got.Images[0].Path != img.Path || got.Content != "" || got.IsError {
		t.Errorf("the result %+v", got)
	}
	if seen := m.reqs[1].Messages[2]; len(seen.Images) != 1 {
		t.Errorf("the model saw %+v", seen)
	}

	b, _ := newAgent(t, Config{Tools: []Tool{look}}, "tool:look:{}", "no picture")
	res, _, _ = run(t, b, User("look"))
	if got := res.Messages[1]; !got.IsError || got.Content != ErrNoVision.Error() || len(got.Images) > 0 {
		t.Errorf("without vision, the result %+v", got)
	}
	history := []Message{User("look"), {Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c", Name: "look", Input: "{}"}}}, {Role: RoleTool, ToolCallID: "c", Images: []Image{img}}}
	seen := b.View(Turn{History: history}).Messages[2]
	if len(seen.Images) > 0 || seen.Content != "[an image, /workspace/a.png, 4x3: not shown, this model does not see images]" {
		t.Errorf("without vision, the model saw %+v", seen)
	}
	if err := AddImage(context.Background(), img); err == nil {
		t.Error("AddImage outside a tool call")
	}
}
