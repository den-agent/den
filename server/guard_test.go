package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/den-agent/den/sandbox"

	"github.com/den-agent/den/api"
	"github.com/den-agent/den/egress"
)

// A guard turn may not name a source as the check's.
// F-GRD-01 E1.
func TestCheckGuard(t *testing.T) {
	src := []api.Source{{Name: api.GuardSource}}
	if p := checkGuard(&api.Guard{}, src); !strings.Contains(p, `"guard"`) {
		t.Errorf("guard source on a guard turn: %q", p)
	}
	if p := checkGuard(nil, src); p != "" {
		t.Errorf("no guard: %q", p)
	}
}

// The values an answer names follow a turn's secrets' rules, may not
// rename a value the turn has, and stay within api.MaxSecrets in all.
// F-GRD-01 E4.
func TestGuardAdd(t *testing.T) {
	g := newGuardTurn(nil, map[string]string{"SHOP_KEY": "sk_test_0123456789", "EMAIL_1": "an.nguyen@example.com"}, nil, slog.Default())
	added, err := g.newValues([]api.Secret{{Name: "EMAIL_2", Value: "binh.tran@example.com"}, {Name: "SHOP_KEY", Value: "sk_test_0123456789"}})
	if err != nil || len(added) != 1 || added["EMAIL_2"] == "" {
		t.Fatalf("added %v, %v", added, err)
	}
	for _, c := range []struct {
		name string
		list []api.Secret
	}{
		{"short", []api.Secret{{Name: "PIN_1", Value: "1234"}}},
		{"bad name", []api.Secret{{Name: "email", Value: "an.nguyen@example.com"}}},
		{"reserved", []api.Secret{{Name: "PATH", Value: "/usr/local/bin"}}},
		{"other value", []api.Secret{{Name: "EMAIL_1", Value: "chi.le@example.com"}}},
	} {
		if _, err := g.newValues(c.list); !errors.Is(err, errGuard) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	many := make([]api.Secret, 0, api.MaxSecrets-1)
	for i := range api.MaxSecrets - 1 {
		many = append(many, api.Secret{Name: "V_" + string(rune('A'+i)), Value: "value-" + string(rune('a'+i)) + "-0123"})
	}
	if _, err := g.newValues(many); !errors.Is(err, errGuard) {
		t.Errorf("past %d in all: %v", api.MaxSecrets, err)
	}
}

// "*" counts for no host once the turn has a secret, even one a guard's
// answer added mid-turn.
// F-SEC-01 A2.
func TestEgressEveryShrinks(t *testing.T) {
	g := newGuardTurn(nil, nil, nil, slog.Default())
	e := newEgressTurn(&api.Egress{Hosts: []string{"*"}}, g.names, nil, func() []string { return nil }, slog.Default())
	if d := e.decide(t.Context(), "api.example.com", 443); d.Verdict != egress.Listed {
		t.Fatalf("before a secret: %+v", d)
	}
	g.secrets = map[string]string{"EMAIL_1": "an.nguyen@example.com"} // as an answer adds it
	if d := e.decide(t.Context(), "api.example.com", 443); d.Verdict != egress.Refused {
		t.Fatalf("after a secret: %+v", d)
	}
}

// answering returns a guard whose caller answers every check with res,
// and the inputs of the checks it got.
func answering(t *testing.T, res api.CallResult) (*guardTurn, *[]api.GuardCheck) {
	t.Helper()
	r := newRunning("t1", nil, nil)
	var got []api.GuardCheck
	b := &broker{turn: r, ctx: t.Context(), log: slog.Default(), emit: func(_ string, v any) {
		c, ok := v.(api.Call)
		if !ok {
			t.Fatalf("emitted %T", v)
		}
		var in api.GuardCheck
		if err := json.Unmarshal(c.Input, &in); err != nil {
			t.Fatal(err)
		}
		got = append(got, in)
		r.mu.Lock()
		r.calls[c.ID] <- res
		r.mu.Unlock()
	}}
	return newGuardTurn(b, nil, func() *sandbox.Sandbox { return nil }, slog.Default()), &got
}

// The caller's answers, those den can use and those it cannot: what den
// cannot use withholds the text.
// F-GRD-01 A1, A2, E2, E3, E5.
func TestGuardAnswers(t *testing.T) {
	for _, c := range []struct {
		name     string
		res      api.CallResult
		text     string
		withheld bool
		failed   bool
	}{
		{name: "none", res: api.CallResult{}, text: ""},
		{name: "null", res: api.CallResult{Output: json.RawMessage("null")}},
		{name: "text", res: api.CallResult{Output: json.RawMessage(`{"text":"phone [PHONE]"}`)}, text: "phone [PHONE]"},
		{name: "declined", res: api.CallResult{Declined: &api.Declined{Reason: " a prompt attack "}}, withheld: true},
		{name: "error", res: api.CallResult{Error: "down"}, failed: true},
		{name: "awaiting", res: api.CallResult{Awaiting: true}, failed: true},
		{name: "not an answer", res: api.CallResult{Output: json.RawMessage(`["no"]`)}, failed: true},
		{name: "no sandbox", res: api.CallResult{Output: json.RawMessage(`{"secrets":[{"name":"EMAIL_1","value":"an.nguyen@example.com"}]}`)}, failed: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, got := answering(t, c.res)
			out, err := g.check("", func() *sandbox.Sandbox { return nil })(t.Context(), "phone 0903 123 456")
			if len(*got) != 1 || (*got)[0].Text != "phone 0903 123 456" {
				t.Fatalf("checks %+v", *got)
			}
			if (err != nil) != c.failed || out.Withheld != c.withheld || out.Text != c.text {
				t.Fatalf("got %+v, %v", out, err)
			}
			if c.withheld && out.Reason != "a prompt attack" {
				t.Errorf("reason %q", out.Reason)
			}
			if checks, withheld := g.counts(); checks != 1 || (withheld == 1) != (c.failed || c.withheld) {
				t.Errorf("counts %d, %d", checks, withheld)
			}
			if c.name == "no sandbox" && len(g.names()) != 0 {
				t.Errorf("values the sandbox does not have were kept for the turn: %v", g.names())
			}
		})
	}
}
