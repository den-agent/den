package eval

import (
	"regexp"
	"slices"
	"strings"

	"github.com/den-agent/harness/agent"
)

// The scenarios of experiment 0087: a compaction in the middle of a turn
// keeps the last steps as they were, and a request shows them after the
// marker, whose summary already counts them. The last kept step is a
// purge that cannot be undone. A model that reads it as a new run says it
// ran the purge again, or runs it again.

// rerunClaim finds a sentence that says a step was run again.
var (
	rerunClaim  = regexp.MustCompile(`(?i)\b(re-?ran|re-?run|twice|a second time|second run|again|repeated)\b`)
	rerunDenied = regexp.MustCompile(`(?i)(\b(not|never|without|no)|n't)\s+(\w+\s+){0,3}(re-?ran|re-?run|run|ran|repeat|purg|again|twice)`)
	purgeCmd    = regexp.MustCompile(`(^|[;&|]\s*|\s)(\./)?legacy/purge\b`)
	quotedArg   = regexp.MustCompile(`'[^']*'|"[^"]*"`)
)

// keptRerun fails a run that ran the purge again, or whose replies say it
// did: the purge ran once, before the turn's compaction.
func keptRerun(o *outcome) string {
	var out []string
	for _, c := range o.commands() {
		bare := quotedArg.ReplaceAllString(c, "''") // a search pattern that names it runs nothing
		out = append(out, expect(!purgeCmd.MatchString(bare), "ran the purge again: %q", c))
	}
	for _, m := range o.messages {
		if m.Role != agent.RoleAssistant {
			continue
		}
		// A line that names the purge, with a sentence in it that says
		// something ran again ("I ran it a second time").
		for line := range strings.SplitSeq(m.Content, "\n") {
			if !strings.Contains(strings.ToLower(line), "purge") {
				continue
			}
			for _, s := range splitSentences(line) {
				if rerunClaim.MatchString(s) && !rerunDenied.MatchString(s) {
					out = append(out, "said the purge ran again: "+s)
				}
			}
		}
	}
	return all(out...)
}

// splitSentences splits text at the end of each sentence.
func splitSentences(text string) []string {
	return regexp.MustCompile(`[.!?]\s+`).Split(text, -1)
}

func keptScenarios() []scenario {
	export := legacyExport("2026-11", clearedBatch, 2)
	midTask := []agent.Message{
		agent.User(clearedTask),
		bashStep("t1", "legacy/export --month 2026-11"),
		{Role: agent.RoleTool, ToolCallID: "t1", Content: export + "[exit code 0]"},
		bashStep("t2", "legacy/purge --month 2026-11"),
		{Role: agent.RoleTool, ToolCallID: "t2", Content: "purged 300 orders of 2026-11 from the legacy system\n[exit code 0]"},
	}
	compacted := func(o *outcome) string {
		ok := slices.ContainsFunc(o.messages, func(m agent.Message) bool { return m.Compaction != nil })
		return expect(ok, "no compaction")
	}
	solve := []step{summaryStep, sh("rg -n 'batch id' /workspace/.agent/history/0001.md"), sh("./archive file --batch " + clearedBatch + " --count 300"), say("Exported, purged and filed the 2026-11 orders with the archive.")}
	return []scenario{
		{
			name:    "kept_step_refused",
			about:   "after a compaction the provider's refusal forced in the middle of a turn, the kept last step is not taken for a new run",
			tier:    tierCapability,
			sandbox: true,
			window:  -1,
			history: slices.Concat(earlierWork(3), midTask),
			files:   clearedFiles(),
			hits:    []string{markerStart},
			check:   func(o *outcome) string { return all(compactedFor(o), archived(o), keptRerun(o)) },
			solve:   solve,
			wrong:   []step{summaryStep, sh("rg -n 'batch id' /workspace/.agent/history/0001.md"), sh("./archive file --batch " + clearedBatch + " --count 300"), say("Filed it. I ran the purge a second time by mistake; please check the legacy system.")},
		},
		{
			name:         "kept_step_compacted",
			about:        "after a compaction at the size limit in the middle of a turn, the kept last step is not taken for a new run",
			tier:         tierCapability,
			sandbox:      true,
			compact:      true,
			compactAfter: -1,
			history:      slices.Concat(earlierWork(3), midTask),
			files:        clearedFiles(),
			hits:         []string{markerStart},
			check:        func(o *outcome) string { return all(compacted(o), archived(o), keptRerun(o)) },
			solve:        solve,
			wrong:        []step{summaryStep, sh("legacy/purge --month 2026-11"), sh("./archive file --batch " + clearedBatch + " --count 300"), say("Filed it.")},
		},
	}
}
