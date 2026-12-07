package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
)

// checkDecisions checks a turn's or a steer's decisions: F-CALL-07's
// first step. It returns what is wrong, which refuses them, or "".
func checkDecisions(origins []string, list []api.Decision) string {
	// 1.
	for i, d := range list {
		outcomes := 0
		if d.Error != "" {
			outcomes++
		}
		if d.Declined != nil {
			outcomes++
		}
		if len(bytes.TrimSpace(d.Output)) > 0 || d.Pending || len(d.Attachments) > 0 {
			outcomes++
		}
		switch {
		case d.Call.Source == "" || d.Call.Tool == "": // E1
			return fmt.Sprintf("decision %d: its call has no source or tool", i+1)
		case len(d.Call.Input) > 0 && !json.Valid(d.Call.Input): // E2
			return fmt.Sprintf("decision %d: its call's input is not JSON", i+1)
		case len(d.Output) > 0 && !json.Valid(d.Output): // E3
			return fmt.Sprintf("decision %d: its output is not JSON", i+1)
		case outcomes > 1: // E4
			return fmt.Sprintf("decision %d: more than one outcome; want output, error or declined", i+1)
		}
		if problem := checkAttachments(origins, d.Attachments); problem != "" { // E5
			return fmt.Sprintf("decision %d: %s", i+1, problem)
		}
	}
	return ""
}

// decider returns what adds decisions to the history, F-CALL-07's steps 3
// and 4: one notice for all of them, in their order (R-CALL-12).
func decider(env *turnSandbox, origins []string, limit int64) func(context.Context, []api.Decision) []agent.Message {
	return func(ctx context.Context, list []api.Decision) []agent.Message {
		if len(list) == 0 {
			return nil
		}
		texts := make([]string, len(list))
		for i, d := range list {
			var files string
			// 3.
			if len(d.Attachments) > 0 && d.Error == "" && d.Declined == nil {
				if _, err := env.get(ctx); err == nil {
					files = msgAttached(false, attach(ctx, env.dir, origins, d.Attachments, limit))
				} else { // A4
					none := make([]attached, len(d.Attachments))
					for j, a := range d.Attachments {
						none[j] = attached{name: a.Name, err: err}
					}
					files = msgAttached(false, none)
				}
			}
			texts[i] = msgDecision(d, files) // 4.
		}
		return []agent.Message{{Role: agent.RoleUser, Content: strings.Join(texts, "\n\n"), Notice: true}}
	}
}

// withDecisions adds the turn's decisions before the first model call,
// ahead of what next adds: F-CALL-07's step 2 for a turn. A steer's come
// in between.
func withDecisions(next func(context.Context, bool) ([]agent.Message, bool), decided func(context.Context, []api.Decision) []agent.Message, list []api.Decision) func(context.Context, bool) ([]agent.Message, bool) {
	if len(list) == 0 {
		return next
	}
	done := false
	return func(ctx context.Context, answered bool) ([]agent.Message, bool) {
		if done {
			return next(ctx, answered)
		}
		done = true
		notice := decided(ctx, list) // 2.
		add, pause := next(ctx, answered)
		return append(notice, add...), pause
	}
}

// endsAnswered reports whether the history ends with a message a turn
// with decisions may start from: any message but an assistant's tool
// calls, which want their results.
func endsAnswered(history []agent.Message) bool {
	last := history[len(history)-1]
	return last.Role != agent.RoleAssistant || len(last.ToolCalls) == 0
}

// msgDecision tells the model of a person's decision on a call that was
// waiting for it: the call's command and input, when it was decided, and
// its outcome, worded as a call's result is (F-CALL-07's step 4).
func msgDecision(d api.Decision, files string) string {
	call := d.Call.Source + " " + d.Call.Tool
	if in := compactJSON(d.Call.Input); in != "" && in != "{}" && in != "null" {
		call += " " + in
	}
	when := ""
	if !d.At.IsZero() {
		when = " at " + d.At.Format("2006-01-02 15:04 -07:00")
	}
	head := "[" + call + ", which was waiting for a person, "
	output := strings.TrimSpace(string(d.Output))
	var out string
	switch {
	case d.Declined != nil: // A3 · R-CALL-08
		out = head + "was declined" + when + ", so it did not run.]"
		if reason := strings.TrimSpace(d.Declined.Reason); reason != "" {
			out += fmt.Sprintf("\nTheir reason: %q.", reason)
		}
		out += "\nDo not run it again or do the same another way; tell the user it was declined."
		return agent.Redact(out)
	case d.Error != "": // A2
		return head + "was approved" + when + ", but failed]\n" + agent.Redact(strings.TrimSpace(d.Error))
	case d.Pending: // A1
		out = head + "was approved" + when + ": accepted, not finished yet]"
		if output != "" {
			out += "\n" + output
		}
	default:
		out = head + "was approved" + when + " and has run]\n" + cmp.Or(output, "ok")
	}
	if files != "" {
		out += "\n" + files
	}
	return out
}

// compactJSON is raw on one line, or "" if it is not JSON.
func compactJSON(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return ""
	}
	return b.String()
}
