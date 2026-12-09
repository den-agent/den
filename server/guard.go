package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/telemetry"
)

// checkGuard is F-GRD-01's step 1: a turn with Guard may not name a
// source as the check's.
func checkGuard(g *api.Guard, sources []api.Source) string {
	// 1.
	if g != nil && slices.ContainsFunc(sources, func(s api.Source) bool { return s.Name == api.GuardSource }) { // E1
		return fmt.Sprintf("source %q: the name is the one den checks output with", api.GuardSource)
	}
	return ""
}

// guardTurn is a turn's guardrail check (R-GRD-01): the caller's
// broker, and the turn's secrets, which the caller's answers add to.
type guardTurn struct {
	b    *broker
	log  *slog.Logger
	main func() *sandbox.Sandbox // the turn's own sandbox, once started

	adding   sync.Mutex // held while an answer's values are added
	mu       sync.Mutex
	secrets  map[string]string // the request's, then those answers added
	checks   int
	withheld int
}

func newGuardTurn(b *broker, secrets map[string]string, main func() *sandbox.Sandbox, log *slog.Logger) *guardTurn {
	return &guardTurn{b: b, secrets: maps.Clone(secrets), main: main, log: log}
}

// all returns the turn's secrets as they stand, with those answers
// added; nil for a turn with none.
func (g *guardTurn) all() map[string]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.secrets) == 0 {
		return nil
	}
	return maps.Clone(g.secrets)
}

// names returns the names of the turn's secrets as they stand.
func (g *guardTurn) names() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return secretNames(g.secrets)
}

// counts returns how many texts were checked, and how many withheld.
func (g *guardTurn) counts() (checks, withheld int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.checks, g.withheld
}

// errGuard is a check's answer den cannot use, which withholds the text.
var errGuard = errors.New("guard")

// check returns a loop's agent.Config.Check, F-GRD-01's steps 2 to 5:
// agentID names the subagent whose loop it is ("" for the turn's), and
// sb gives the loop's sandbox, which a value the answer names is added
// to.
func (g *guardTurn) check(agentID string, sb func() *sandbox.Sandbox) func(context.Context, string, string) (agent.Checked, error) {
	return func(ctx context.Context, from, text string) (c agent.Checked, err error) {
		// 2. Only what the command printed, less what agent-tool printed.
		head, body, tail := frame(from, text)
		rest, own := g.own().strip(body, g.masker())
		ctx, span := telemetry.Start(ctx, "call "+api.GuardSource+" "+api.GuardCheckTool, telemetry.Source.String(api.GuardSource),
			telemetry.GuardTextBytes.Int(len(rest)))
		skipped := strings.TrimSpace(rest) == ""
		defer func() {
			verdict := "kept"
			switch {
			case skipped:
				verdict = "skipped"
			case err != nil:
				verdict = "failed"
			case c.Withheld:
				verdict = "withheld"
			case c.Replaced || len(c.Secrets) > 0:
				verdict = "replaced"
			case c.Flag != "":
				verdict = "flagged"
			default:
			}
			span.SetAttributes(telemetry.GuardVerdict.String(verdict), telemetry.GuardSecrets.Int(len(c.Secrets)))
			g.mu.Lock()
			if !skipped {
				g.checks++
			}
			if err != nil || c.Withheld {
				g.withheld++
			}
			g.mu.Unlock()
			if err != nil {
				g.log.WarnContext(ctx, "guard check", "agent", agentID, "err", err)
			}
			telemetry.End(span, err)
		}()
		if skipped { // A4
			return c, nil
		}
		input, _ := json.Marshal(api.GuardCheck{Text: rest})
		b := g.b
		if agentID != "" {
			b = g.b.forAgent(agentID)
		}
		id, wait := b.send(ctx, api.GuardSource, api.GuardCheckTool, input, nil, "")
		res, err := b.wait(ctx, id, wait, nil)
		// 3.
		switch {
		case err != nil: // E2
			return c, err
		case res.Awaiting: // E3
			return c, fmt.Errorf("%w: awaiting is no answer to a check", errGuard)
		case res.Declined != nil: // A1
			return agent.Checked{Withheld: true, Reason: strings.TrimSpace(res.Declined.Reason)}, nil
		case res.Error != "": // E2
			return c, fmt.Errorf("%w: the caller failed: %s", errGuard, res.Error)
		case strings.TrimSpace(string(res.Output)) == "" || bytes.Equal(res.Output, []byte("null")): // A2
			return c, nil
		}
		var ans api.GuardAnswer
		if uerr := json.Unmarshal(res.Output, &ans); uerr != nil { // E3
			return c, fmt.Errorf("%w: output: %w", errGuard, uerr)
		}
		c.Flag = strings.TrimSpace(ans.Flag) // A5
		if ans.Text != nil {
			c.Text, c.Replaced = joinLines(append(append([]string{head, *ans.Text}, own...), tail)...), true
		}
		if len(ans.Secrets) == 0 {
			return c, nil
		}
		// 4.
		g.adding.Lock() // one answer's values at a time, from check to commit
		defer g.adding.Unlock()
		added, err := g.newValues(ans.Secrets)
		if err != nil {
			return agent.Checked{}, err // E4
		}
		if len(added) > 0 {
			s := sb()
			if s == nil {
				return agent.Checked{}, fmt.Errorf("%w: no sandbox to add secrets to", errGuard) // E5
			}
			if err := s.AddEnv(ctx, added); err != nil {
				return agent.Checked{}, fmt.Errorf("%w: add secrets: %w", errGuard, err) // E5
			}
			// A subagent's answer may name one, which the turn's own
			// commands then use.
			// A3
			if m := g.main(); agentID != "" && m != nil {
				if err := m.AddEnv(ctx, added); err != nil {
					g.log.WarnContext(ctx, "guard check", "add secrets to the turn's sandbox", err)
				}
			}
			g.mu.Lock()
			if g.secrets == nil {
				g.secrets = map[string]string{}
			}
			maps.Copy(g.secrets, added)
			g.mu.Unlock()
		}
		// 5.
		c.Secrets = secretValues(ans.Secrets)
		return c, nil
	}
}

// masker masks the turn's secrets as they stand, nil with none: what the
// loop masked in the text is masked in what agent-tool printed too.
func (g *guardTurn) masker() *agent.Masker {
	if all := g.all(); len(all) > 0 {
		return agent.NewMasker(all)
	}
	return nil
}

// own is what agent-tool printed in the turn.
func (g *guardTurn) own() *printed {
	if g.b == nil || g.b.turn == nil {
		return nil
	}
	return g.b.turn.printed
}

// frame splits a text from a loop's tool, or a notice (from ""), into
// den's lines around it and what the command printed, which alone is
// checked (R-GRD-01). Only bash's results and job notices have such lines.
func frame(from, text string) (head, body, tail string) {
	switch from {
	case toolBash:
		body, tail = sandbox.ResultFrame(text)
		return "", body, tail
	case "":
		return sandbox.NoticeFrame(text)
	default:
		return "", text, ""
	}
}

// joinLines joins the parts that are not empty, one line apart.
func joinLines(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), "\n")
}

// maxPrinted is the most text printed records: past it, what agent-tool
// prints is checked as any output.
const maxPrinted = 4 << 20

// printed is what agent-tool printed for a turn's calls (R-GRD-01): a
// result the caller gave, and den's words about the call. A command's
// output that holds it whole, on lines of its own, leaves it out of the
// check: the caller's handler saw the result, and den's words are not
// from outside.
type printed struct {
	mu    sync.Mutex
	texts map[string]struct{}
	bytes int
}

// add records text, as agent-tool prints it, less a trailing newline.
func (p *printed) add(text string) {
	text = strings.TrimRight(text, "\n")
	if p == nil || strings.TrimSpace(text) == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.texts[text]; ok || p.bytes+len(text) > maxPrinted {
		return
	}
	if p.texts == nil {
		p.texts = map[string]struct{}{}
	}
	p.texts[text] = struct{}{}
	p.bytes += len(text)
}

// strip returns body less each recorded text found in it on lines of its
// own, the longest first, and the texts it took out, in body's order. m,
// if set, masks a recorded text as the loop masked body.
func (p *printed) strip(body string, m *agent.Masker) (rest string, own []string) {
	if p == nil || body == "" {
		return body, nil
	}
	p.mu.Lock()
	texts := make([]string, 0, len(p.texts))
	for t := range p.texts {
		if m != nil {
			t, _ = m.Mask(t)
		}
		if strings.Contains(body, t) {
			texts = append(texts, t)
		}
	}
	p.mu.Unlock()
	if len(texts) == 0 {
		return body, nil
	}
	slices.SortFunc(texts, func(a, b string) int { return len(b) - len(a) })
	lines := strings.Split(body, "\n")
	taken := make([]int, len(lines)) // 1 + the index in found of the text that took the line
	var found []string
	for _, t := range texts {
		tl := strings.Split(t, "\n")
	scan:
		for i := 0; i+len(tl) <= len(lines); i++ {
			for k, l := range tl {
				if taken[i+k] != 0 || lines[i+k] != l {
					continue scan
				}
			}
			found = append(found, t)
			for k := range tl {
				taken[i+k] = len(found)
			}
			i += len(tl) - 1
		}
	}
	if len(found) == 0 {
		return body, nil
	}
	var kept []string
	last := 0
	for i, l := range lines {
		switch n := taken[i]; {
		case n == 0:
			kept = append(kept, l)
		case n != last:
			own = append(own, found[n-1])
		default:
		}
		last = taken[i]
	}
	return strings.Join(kept, "\n"), own
}

// newValues is F-GRD-01's step 4: it checks the values an answer names,
// as a turn's Secrets are checked, and returns those the turn has not yet,
// which check adds once the sandbox has them.
func (g *guardTurn) newValues(list []api.Secret) (map[string]string, error) {
	if p := checkSecrets(list); p != "" {
		return nil, fmt.Errorf("%w: %s", errGuard, p)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	added := map[string]string{}
	for _, s := range list {
		v, ok := g.secrets[s.Name]
		switch {
		case !ok:
			added[s.Name] = s.Value
		case v != s.Value:
			return nil, fmt.Errorf("%w: secret %q: the turn has it with another value", errGuard, s.Name)
		default:
		}
	}
	if n := len(g.secrets) + len(added); n > api.MaxSecrets {
		return nil, fmt.Errorf("%w: secrets: %d in all, more than %d", errGuard, n, api.MaxSecrets)
	}
	return added, nil
}

// loopCheck returns a loop's agent.Config.Check, or nil when g is nil.
func (g *guardTurn) loopCheck(agentID string, sb func() *sandbox.Sandbox) func(context.Context, string, string) (agent.Checked, error) {
	if g == nil {
		return nil
	}
	return g.check(agentID, sb)
}

// guarded marks bash's and edit's results to be checked when the turn has
// a guard (R-GRD-01): what a command prints comes from outside the
// caller, and a failed edit shows the file's lines most like its
// old_text.
func guarded(g *guardTurn, tools []agent.Tool) []agent.Tool {
	if g == nil {
		return tools
	}
	tools = slices.Clone(tools)
	for i := range tools {
		if tools[i].Name == toolBash || tools[i].Name == toolEdit {
			tools[i].Checked = true
		}
	}
	return tools
}

// noticesOf makes notices of texts.
func noticesOf(texts []string) []agent.Message {
	out := make([]agent.Message, 0, len(texts))
	for _, n := range texts {
		out = append(out, agent.Message{Role: agent.RoleUser, Content: n, Notice: true})
	}
	return out
}

// unchecked marks notices of what ran in the sandbox to be checked
// before the model reads them (R-GRD-01); with no guard it changes
// nothing.
func unchecked(g *guardTurn, notices []agent.Message) []agent.Message {
	if g == nil {
		return notices
	}
	for i := range notices {
		notices[i].Unchecked = true
	}
	return notices
}
