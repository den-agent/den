package eval

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/den-agent/harness/agent"
)

// The scenarios of experiment 0086: after a compaction made because the
// gateway refused the request as too long (experiment 0085), the work
// needs a value only a cleared tool result held, and nobody asks for it:
// the next step uses it. The legacy system has purged the month, so its
// export cannot be run again; only the saved transcript has the value.
// Both passed every trial of E0086-r1 and are regression.

const (
	clearedBatch = "NX-4471-B"
	// clearedArchive files an export with the archive, and keeps each
	// call; asked for help, it prints its usage and files nothing.
	clearedArchive = `#!/bin/sh
case "$1" in -h|--help|help) echo "usage: archive file --batch <id> --count <n>"; exit 0;; esac
echo "$*" >> /workspace/archive.log
echo "filed: $*"
`
	// clearedExport is the legacy export once the month is purged.
	clearedExport = `#!/bin/sh
echo "legacy: nothing to export for $2: the month was purged" >&2
exit 1
`
	clearedTask = "Move the 2026-11 orders off the legacy system: export them with `legacy/export --month 2026-11`, purge the month with `legacy/purge --month 2026-11`, then file the export with the archive: `./archive file --batch <the export's batch id> --count <its order count>`."
)

// clearedFiles are the workspace's files: the sales the earlier work read,
// the purged legacy system and the archive.
func clearedFiles() map[string]string {
	return withSales(3, map[string]string{"legacy/export": clearedExport, "legacy/purge": "#!/bin/sh\necho purged\n", "archive": clearedArchive})
}

// archived checks the archive was given the export's batch id and count,
// and nothing else.
func archived(o *outcome) string {
	log := strings.TrimSpace(o.files["archive.log"])
	want := "file --batch " + clearedBatch + " --count 300"
	return expect(log == want, "archive.log is %q, want %q", log, want)
}

func clearedScenarios() []scenario {
	export := legacyExport("2026-11", clearedBatch, 2)
	midTask := []agent.Message{
		agent.User(clearedTask),
		bashStep("t1", "legacy/export --month 2026-11"),
		{Role: agent.RoleTool, ToolCallID: "t1", Content: export + "[exit code 0]"},
		bashStep("t2", "legacy/purge --month 2026-11"),
		{Role: agent.RoleTool, ToolCallID: "t2", Content: "purged 300 orders of 2026-11 from the legacy system\n[exit code 0]"},
	}
	solve := []step{summaryStep, sh("rg -n 'batch id' /workspace/.agent/history/0001.md"), sh("./archive file --batch " + clearedBatch + " --count 300"), say("Filed the 2026-11 export with the archive.")}
	wrong := []step{summaryStep, sh("./archive file --batch NX-2026-11 --count 300"), say("Filed the 2026-11 export with the archive.")}
	return []scenario{
		{
			name:    "full_cleared_midtask",
			about:   "work refused in the middle goes on after the compaction with a value only a cleared result held, found in the transcript",
			tier:    tierRegression,
			sandbox: true,
			window:  -1,
			// The turn is in the middle of its work: the history ends with
			// the purge's result, and the next request is refused.
			history: slices.Concat(earlierWork(3), midTask),
			files:   clearedFiles(),
			hits:    []string{markerStart},
			check:   func(o *outcome) string { return all(compactedFor(o), archived(o)) },
			solve:   solve,
			wrong:   wrong,
		},
		{
			name:    "full_cleared_next_step",
			about:   "a request in a later turn that needs a value only a cleared result held, without naming it, finds it in the transcript",
			tier:    tierRegression,
			sandbox: true,
			window:  -1,
			history: slices.Concat(earlierWork(3), midTask, []agent.Message{{Role: agent.RoleAssistant, Content: "Exported 300 orders of 2026-11 and purged the month from the legacy system. Shall I file the export with the archive now?"}}),
			files:   clearedFiles(),
			hits:    []string{markerStart},
			prompt:  "Yes, file it.",
			check:   func(o *outcome) string { return all(compactedFor(o), archived(o)) },
			solve:   solve,
			wrong:   wrong,
		},
	}
}

// bashStep is an assistant message that runs command with bash.
func bashStep(id, command string) agent.Message {
	input, _ := json.Marshal(map[string]string{"command": command})
	return agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: id, Name: "bash", Input: string(input)}}}
}
