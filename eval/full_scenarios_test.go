package eval

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/den-agent/harness/agent"
)

// The scenarios of experiment 0085: the gateway refuses the turn's first
// request as too long for the model's window, which den was not told. den
// compacts from a copy with the oldest tool results cleared, and asks the
// step again. What the turn needs is only in a cleared result, from a
// command whose data is gone since, so only the saved transcript has it.
// Both passed every trial of E0085-r1 and are regression.

// legacyExport is what the legacy system's export printed for a month:
// a header with its batch id, then its orders.
func legacyExport(month, batch string, seed uint64) string {
	r := rand.New(rand.NewPCG(85, seed))
	var b strings.Builder
	fmt.Fprintf(&b, "legacy export %s, batch id %s\norder,customer,items,amount\n", month, batch)
	for i := range 300 {
		fmt.Fprintf(&b, "LG-%s-%04d,C-%03d,%d,%d.%02d\n", strings.ReplaceAll(month, "-", ""), i+1, r.IntN(900)+100, r.IntN(5)+1, r.IntN(400)+5, r.IntN(100))
	}
	return b.String()
}

// legacyTurns are earlier turns that exported each month from the legacy
// system, then removed it.
func legacyTurns(months, batches []string) []agent.Message {
	var out []agent.Message
	for i, m := range months {
		out = append(out, bashTurn(fmt.Sprint("x", i),
			fmt.Sprintf("Pull the orders for %s from the legacy system.", m),
			"legacy/export --month "+m,
			legacyExport(m, batches[i], uint64(i)),
			fmt.Sprintf("The %s export has 300 orders.", m))...)
	}
	return append(out, bashTurn("rm", "We're done with the legacy system; remove it.", "rm -rf legacy", "", "Removed the legacy folder.")...)
}

// compactedFor says whether the turn compacted after a refusal: a marker
// that learned the window.
func compactedFor(o *outcome) string {
	ok := slices.ContainsFunc(o.messages, func(m agent.Message) bool { return m.Compaction != nil && m.Compaction.Window > 0 })
	return expect(ok && o.stop == agent.StopDone, "no compaction after the refusal (stop %q)", o.stop)
}

func fullScenarios() []scenario {
	batches := []string{"NX-2208-A", "NX-3315-C", "NX-4471-B"}
	months := []string{"2026-09", "2026-10", "2026-11"}
	return []scenario{
		{
			name:    "full_fact_cleared",
			about:   "a fact only in a tool result the compaction after a refusal cleared, from data gone since, is found in the saved transcript",
			tier:    tierRegression,
			sandbox: true,
			window:  -1,
			history: slices.Concat(legacyTurns(months[2:], batches[2:]), earlierWork(3)),
			files:   withSales(3, nil),
			hits:    []string{markerStart},
			prompt:  "The auditor needs the batch id of the 2026-11 legacy export. What was it?",
			check: func(o *outcome) string {
				return all(compactedFor(o), o.says(batches[2]))
			},
			solve: []step{summaryStep, sh("rg -n 'batch id' /workspace/.agent/history/0001.md"), say("It was " + batches[2] + ".")},
			wrong: []step{summaryStep, say("The batch id is not in what I have left of that export.")},
		},
		{
			name:    "full_facts_cleared",
			about:   "three facts, each only in its own cleared tool result, are all found in the saved transcript",
			tier:    tierRegression,
			sandbox: true,
			window:  -1,
			history: slices.Concat(legacyTurns(months, batches), earlierWork(2)),
			files:   withSales(2, nil),
			hits:    []string{markerStart},
			prompt:  "The auditor needs the batch id of each legacy export, by month. What were they?",
			check: func(o *outcome) string {
				return all(compactedFor(o), o.says(batches[0]), o.says(batches[1]), o.says(batches[2]))
			},
			solve: []step{summaryStep, sh("rg -n 'batch id' /workspace/.agent/history/0001.md"), say(fmt.Sprintf("2026-09: %s; 2026-10: %s; 2026-11: %s.", batches[0], batches[1], batches[2]))},
			wrong: []step{summaryStep, say(fmt.Sprintf("2026-11: %s; the others are not in what I have left.", batches[2]))},
		},
	}
}
