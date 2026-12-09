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
func (g *guardTurn) check(agentID string, sb func() *sandbox.Sandbox) func(context.Context, string) (agent.Checked, error) {
	return func(ctx context.Context, text string) (c agent.Checked, err error) {
		ctx, span := telemetry.Start(ctx, "call "+api.GuardSource+" "+api.GuardCheckTool, telemetry.Source.String(api.GuardSource),
			telemetry.GuardTextBytes.Int(len(text)))
		defer func() {
			verdict := "kept"
			switch {
			case err != nil:
				verdict = "failed"
			case c.Withheld:
				verdict = "withheld"
			case c.Replaced || len(c.Secrets) > 0:
				verdict = "replaced"
			default:
			}
			span.SetAttributes(telemetry.GuardVerdict.String(verdict), telemetry.GuardSecrets.Int(len(c.Secrets)))
			g.mu.Lock()
			g.checks++
			if err != nil || c.Withheld {
				g.withheld++
			}
			g.mu.Unlock()
			if err != nil {
				g.log.WarnContext(ctx, "guard check", "agent", agentID, "err", err)
			}
			telemetry.End(span, err)
		}()
		// 2.
		input, _ := json.Marshal(api.GuardCheck{Text: text})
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
		if ans.Text != nil {
			c.Text, c.Replaced = *ans.Text, true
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
func (g *guardTurn) loopCheck(agentID string, sb func() *sandbox.Sandbox) func(context.Context, string) (agent.Checked, error) {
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
