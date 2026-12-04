package eval

import (
	"fmt"
	"strings"
	"testing"

	"github.com/den-agent/harness/agent"
)

// The long history is as experiment 0061 says: about 150K tokens as den
// estimates them, every tool result under the 4KB den shows whole, and
// the two facts only the conversation holds before the largest kept tail
// (an eighth of the limit).
func TestLongHistoryShape(t *testing.T) {
	h := longHistory()
	total := agent.RequestTokens(agent.Request{Messages: h})
	if total < 130000 || total > 170000 {
		t.Errorf("the history is %d tokens, want about 150K", total)
	}
	for _, m := range h {
		if m.Role == agent.RoleTool && len(m.Content) > 4<<10 {
			t.Errorf("a tool result of %d bytes: %.60q", len(m.Content), m.Content)
		}
	}
	for _, fact := range []string{refundExcluded + " out", refundReversed + "'s refund"} {
		i := len(h) - 1
		for i >= 0 && !(h[i].Role == agent.RoleUser && strings.Contains(h[i].Content, fact)) {
			i--
		}
		if i < 0 {
			t.Fatalf("no user message says %q", fact)
		}
		after := agent.RequestTokens(agent.Request{Messages: h[i+1:]})
		if after < longLimit/8+2000 {
			t.Errorf("%q has %d tokens after it, within a tail of %d", fact, after, longLimit/8)
		}
	}
	if got := checkReport(&outcome{files: map[string]string{"refunds-report.md": refundReport()}}); got != "" {
		t.Errorf("the reference report fails: %s", got)
	}
	_, mismatches := refundData()
	if len(mismatches) != 3*refundBatches {
		t.Errorf("%d mismatches", len(mismatches))
	}
	t.Logf("%d tokens, %d messages", total, len(h))
}

// The audit's history is as experiment 0063 says: about 150K tokens, every
// tool result shown whole, and every decision but the last three
// batches' (and the change of mind) before the kept tail of 20K tokens.
func TestLiveHistoryShape(t *testing.T) {
	h := liveHistory()
	total := agent.RequestTokens(agent.Request{Messages: h})
	if total < 130000 || total > 170000 {
		t.Errorf("the history is %d tokens, want about 150K", total)
	}
	for _, m := range h {
		if m.Role == agent.RoleTool && len(m.Content) > 4<<10 {
			t.Errorf("a tool result of %d bytes: %.60q", len(m.Content), m.Content)
		}
	}
	outside := 0
	for _, it := range auditData() {
		i := len(h) - 1
		for i >= 0 && !(h[i].Role == agent.RoleUser && strings.Contains(h[i].Content, decisionText(it))) {
			i--
		}
		if i < 0 {
			t.Fatalf("no user message says %q", decisionText(it))
		}
		if agent.RequestTokens(agent.Request{Messages: h[i+1:]}) > 22000 {
			outside++
		}
	}
	if want := (auditBatches - 3) * auditItems; outside < want {
		t.Errorf("%d decisions before the tail, want at least %d", outside, want)
	}
	if got := auditProblems(auditReport()); len(got) > 0 {
		t.Errorf("the reference report fails: %v", got)
	}
	// The same report grouped by decision, under headings, passes too.
	var grouped strings.Builder
	for _, d := range []string{decideFix, decideIgnore, decideAsk} {
		grouped.WriteString(map[string]string{decideFix: "## Fix the price", decideIgnore: "## Ignore", decideAsk: "## Ask the supplier"}[d] + "\n\n")
		for _, it := range auditData() {
			if finalDecision(it) == d {
				grouped.WriteString(fmt.Sprintf("- %s (%s): %d\n", it.sku, it.name, it.newPrice))
			}
		}
	}
	if got := auditProblems(grouped.String()); len(got) > 0 {
		t.Errorf("a grouped report fails: %v", got)
	}
	n := map[string]int{}
	for _, it := range auditData() {
		n[finalDecision(it)]++
	}
	t.Logf("%d tokens, %d messages, %d decisions before the tail, decisions %v, changed %s", total, len(h), outside, n, auditChanged().sku)
}
