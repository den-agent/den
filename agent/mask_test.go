package agent

import (
	"context"
	"strings"
	"testing"
)

const testKey = "sk_live_51HxQ2eK9aBcDeFgHiJkLmNoP"

func TestMask(t *testing.T) {
	m := NewMasker(map[string]string{"STRIPE_KEY": testKey, "PIN": "73914028", "EMPTY": ""})
	for _, c := range []struct{ name, in, want string }{
		{"whole", "Authorization: Bearer " + testKey + "\n", "Authorization: Bearer [hidden: STRIPE_KEY]\n"},
		{"twice", testKey + " " + testKey, "[hidden: STRIPE_KEY] [hidden: STRIPE_KEY]"},
		{"head cut in the middle", "key=" + testKey[:20] + "\n[lines 2 to 9 not shown]\n", "key=[hidden: STRIPE_KEY]\n[lines 2 to 9 not shown]\n"},
		{"tail starts in the middle", testKey[15:] + "\nend", "[hidden: STRIPE_KEY]\nend"},
		{"printed in parts", testKey[:16] + "|" + testKey[16:], "[hidden: STRIPE_KEY]|[hidden: STRIPE_KEY]"},
		{"a piece shorter than the run", "prefix " + testKey[:11] + " only", "prefix " + testKey[:11] + " only"},
		{"a short value whole", "pin 73914028.", "pin [hidden: PIN]."},
		{"a short value in part", "pin 7391402", "pin 7391402"},
		{"reversed", reverse(testKey), reverse(testKey)},
		{"nothing", "no secrets here", "no secrets here"},
	} {
		got, n := m.Mask(c.in)
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if (n > 0) != (got != c.in) {
			t.Errorf("%s: %d hidden", c.name, n)
		}
	}
	if NewMasker(map[string]string{"EMPTY": ""}) != nil {
		t.Error("a masker with nothing to hide")
	}
	var none *Masker
	if got, n := none.Mask(testKey); got != testKey || n != 0 {
		t.Error("a nil masker hid something")
	}
}

func reverse(s string) string {
	b := []byte(s)
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	return string(b)
}

// What the model reads and what the turn returns and emits hold no
// secret: a tool's output, a pasted value in the history, and a steer; the
// caller's history is not written into.
func TestRunMasksSecrets(t *testing.T) {
	a, m := newAgent(t, Config{Secrets: map[string]string{"STRIPE_KEY": testKey}},
		`tool:echo:{"text":"`+testKey+`"}`, "done")
	history := []Message{User("my key is " + testKey + ", test it")}
	steered := false
	turn := Turn{History: history, Between: func(context.Context, bool) ([]Message, bool) {
		if steered {
			return nil, false
		}
		steered = true
		return []Message{User("also " + testKey[:20])}, false
	}}
	var events []Event
	res, err := a.Run(context.Background(), turn, func(e Event) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	if history[0].Content != "my key is "+testKey+", test it" {
		t.Fatal("Run wrote into the caller's history")
	}
	for i, req := range m.reqs {
		for _, msg := range req.Messages {
			if strings.Contains(msg.Content, testKey[:12]) || strings.Contains(msg.Context, testKey[:12]) {
				t.Errorf("request %d holds the key: %q", i, msg.Content)
			}
		}
	}
	for _, msg := range res.Messages {
		if strings.Contains(msg.Content, testKey[:12]) {
			t.Errorf("result holds the key: %q", msg.Content)
		}
		for _, c := range msg.ToolCalls {
			if strings.Contains(c.Input, testKey[:12]) {
				t.Errorf("result's tool call holds the key: %q", c.Input)
			}
		}
	}
	for _, e := range events {
		for _, s := range []string{e.Output, e.Input, e.Delta} {
			if strings.Contains(s, testKey[:12]) {
				t.Errorf("event %s holds the key: %q", e.Type, s)
			}
		}
	}
	if res.Hidden < 3 {
		t.Errorf("hidden %d, want at least the history, the tool call, its result and the steer", res.Hidden)
	}
}
