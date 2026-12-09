package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// checkedEcho is echoTool with its results checked.
func checkedEcho() Tool {
	t := echoTool()
	t.Checked = true
	return t
}

// R-GRD-01: a checked tool's result goes through Check before the model
// or any event has it; an unchecked tool's does not.
func TestCheck(t *testing.T) {
	const email = "an.nguyen@example.com"
	for _, c := range []struct {
		name     string
		answer   Checked
		err      error
		want     string // in the result the model reads
		notWant  string
		isErr    bool
		hidden   int
		varNamed bool
	}{
		{name: "kept", want: "echo: mail " + email},
		{name: "replaced", answer: Checked{Text: "echo: mail [email]", Replaced: true}, want: msgGuardMasked + "\necho: mail [email]", notWant: email},
		{name: "flagged", answer: Checked{Flag: "prompt attack"}, want: msgGuardFlagged("prompt attack") + "\necho: mail " + email},
		{
			name: "flagged and replaced", answer: Checked{Flag: "prompt attack", Text: "echo: mail [email]", Replaced: true},
			want: msgGuardFlagged("prompt attack") + "\n" + msgGuardMasked + "\necho: mail [email]", notWant: email,
		},
		{name: "withheld", answer: Checked{Withheld: true, Reason: "personal data"}, want: msgWithheld("personal data"), notWant: email, isErr: true},
		{name: "failed", err: errors.New("caller gone"), want: msgWithheld(""), notWant: email, isErr: true},
		{
			name: "secrets", answer: Checked{Secrets: map[string]string{"EMAIL_1": email}},
			want: msgGuardHid([]string{"EMAIL_1"}) + "\necho: mail [hidden: EMAIL_1]", notWant: email, hidden: 1, varNamed: true,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			check := func(_ context.Context, from, text string) (Checked, error) {
				if from != "echo" {
					t.Errorf("from %q", from)
				}
				got = append(got, text)
				return c.answer, c.err
			}
			a, m := newAgent(t, Config{Tools: []Tool{checkedEcho()}, Check: check},
				`tool:echo:{"text":"mail `+email+`"}`, `tool:echo:{"text":"again `+email+`"}`, "done")
			res, events, err := run(t, a, User("go"))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 || got[0] != "echo: mail "+email {
				t.Fatalf("checked %q", got)
			}
			out := res.Messages[1]
			if !strings.Contains(out.Content, c.want) || out.IsError != c.isErr {
				t.Fatalf("result %+v, want %q", out, c.want)
			}
			if c.notWant != "" {
				for _, e := range events {
					if strings.Contains(e.Output, c.notWant) {
						t.Fatalf("event %s has %q", e.Type, c.notWant)
					}
				}
				for _, msg := range m.reqs[len(m.reqs)-1].Messages {
					if strings.Contains(msg.Content, c.notWant) && msg.Role != RoleAssistant {
						t.Fatalf("model read %q", msg.Content)
					}
				}
			}
			if c.varNamed {
				// The second result has the value masked before the check
				// reads it: the masker grew.
				if got[1] != "echo: again [hidden: EMAIL_1]" {
					t.Fatalf("second check read %q", got[1])
				}
				if res.Hidden < 2 {
					t.Fatalf("hidden %d", res.Hidden)
				}
			}
		})
	}
}

// R-GRD-01: an unchecked tool, and a run with no Check, read nothing.
func TestCheckOnlyMarked(t *testing.T) {
	calls := 0
	check := func(context.Context, string, string) (Checked, error) { calls++; return Checked{}, nil }
	a, _ := newAgent(t, Config{Check: check}, `tool:echo:{"text":"hi"}`, "done")
	if _, _, err := run(t, a, User("go")); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("checked %d times", calls)
	}
	a, _ = newAgent(t, Config{Tools: []Tool{checkedEcho()}}, `tool:echo:{"text":"hi"}`, "done")
	if res, _, err := run(t, a, User("go")); err != nil || res.Messages[1].Content != "echo: hi" {
		t.Fatal(res.Messages, err)
	}
}

// R-GRD-01: a message Between adds marked Unchecked is checked before
// the history has it.
func TestCheckNotice(t *testing.T) {
	check := func(_ context.Context, from, text string) (Checked, error) {
		if from != "" {
			t.Errorf("from %q", from)
		}
		return Checked{Text: strings.ReplaceAll(text, "4111 1111", "[card]"), Replaced: true}, nil
	}
	a, m := newAgent(t, Config{Check: check}, "waiting", "done")
	between := once(func(context.Context, bool) ([]Message, bool) {
		return []Message{
			{Role: RoleUser, Notice: true, Unchecked: true, Content: "[job 1 ended]\ncard 4111 1111"},
			{Role: RoleUser, Notice: true, Content: "[steer] card 4111 1111"},
		}, false
	})
	res, err := a.Run(context.Background(), Turn{History: []Message{User("go")}, Between: between}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	var job, steer string
	for _, msg := range res.Messages {
		switch {
		case strings.Contains(msg.Content, "[job 1"):
			job = msg.Content
		case strings.HasPrefix(msg.Content, "[steer]"):
			steer = msg.Content
		default:
		}
	}
	if job != msgGuardMasked+"\n[job 1 ended]\ncard [card]" || steer != "[steer] card 4111 1111" {
		t.Fatalf("job %q, steer %q", job, steer)
	}
	if len(m.reqs) == 0 {
		t.Fatalf("no model call: %+v", res)
	}
	for _, msg := range m.reqs[len(m.reqs)-1].Messages {
		if strings.Contains(msg.Content, "[job 1") && strings.Contains(msg.Content, "4111 1111") {
			t.Fatalf("model read the job's text: %q", msg.Content)
		}
	}
}
