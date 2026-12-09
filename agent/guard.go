package agent

import (
	"context"
	"maps"
	"slices"
	"strings"
)

// guard is one turn's Config.Check: the masker, which grows as the check
// names values to hide, and the secrets it is built from. It lives in Run,
// so an Agent stays shared between turns.
type guard struct {
	a       *Agent
	secrets map[string]string
	masker  *Masker
}

func (a *Agent) newGuard() *guard {
	return &guard{a: a, secrets: a.cfg.Secrets, masker: a.masker}
}

// refresh adds the values the turn hid since g last looked
// (Config.SecretsNow) to what g masks (R-SEC-04).
func (g *guard) refresh() {
	if g.a.cfg.SecretsNow == nil {
		return
	}
	now := g.a.cfg.SecretsNow()
	fresh := false
	for k, v := range now {
		if old, ok := g.secrets[k]; !ok || old != v {
			fresh = true
			break
		}
	}
	if !fresh {
		return
	}
	all := maps.Clone(g.secrets)
	if all == nil {
		all = map[string]string{}
	}
	maps.Copy(all, now)
	g.secrets, g.masker = all, NewMasker(all)
}

// maskerNow is the masker of the turn's secrets as they stand
// (Config.SecretsNow), for text read apart from the loop, such as an
// aside's.
func (a *Agent) maskerNow() *Masker {
	if a.cfg.SecretsNow == nil {
		return a.masker
	}
	all := maps.Clone(a.cfg.Secrets)
	if all == nil {
		all = map[string]string{}
	}
	maps.Copy(all, a.cfg.SecretsNow())
	return NewMasker(all)
}

// checked says whether a tool's results go through Config.Check.
func (a *Agent) checked(name string) bool {
	return a.cfg.Check != nil && a.tools[name].Checked
}

// check is R-GRD-01: it gives text, already masked, to Config.Check and
// returns what the model reads instead, and whether the text was withheld.
// from is the tool's name, or "" for a message.
func (g *guard) check(ctx context.Context, from, text string, res *Result) (string, bool) {
	if g.a.cfg.Check == nil {
		return text, false
	}
	c, err := g.a.cfg.Check(ctx, from, text)
	switch {
	case err != nil:
		return msgWithheld(""), true
	case c.Withheld:
		return msgWithheld(c.Reason), true
	}
	orig := text
	if c.Replaced {
		text = c.Text
	}
	masked := c.Replaced && c.Text != orig // the caller took something out
	if len(c.Secrets) > 0 {
		all := maps.Clone(g.secrets)
		if all == nil {
			all = map[string]string{}
		}
		maps.Copy(all, c.Secrets)
		g.secrets, g.masker = all, NewMasker(all)
		var k int
		text, k = g.masker.Mask(text)
		res.Hidden += k
		if masked { // hiding the values is not masking: only what else changed is
			o, _ := g.masker.Mask(orig)
			masked = o != text
		}
	}
	var lines []string
	if c.Flag != "" {
		lines = append(lines, msgGuardFlagged(c.Flag))
	}
	if masked {
		lines = append(lines, msgGuardMasked)
	}
	if len(c.Secrets) > 0 {
		lines = append(lines, msgGuardHid(slices.Sorted(maps.Keys(c.Secrets))))
	}
	if len(lines) == 0 {
		return text, false
	}
	return strings.Join(append(lines, text), "\n"), false // first: a result's last line stays its own
}
