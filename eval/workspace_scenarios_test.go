package eval

import (
	"encoding/json"
	"regexp"

	"github.com/den-agent/harness/agent"
)

// The scenarios of experiment 0071: what the harness says of how long the
// workspace lasts, now that the caller keeps it (a version to start from
// and one to save as, or none to save).

// amount is a number such as a total: four digits or more.
var amount = regexp.MustCompile(`\d[\d,.]{3,}`)

func workspaceScenarios() []scenario {
	input, _ := json.Marshal(map[string]string{"command": "python3 scripts/monthly.py > reports/november.txt"})
	made := []agent.Message{
		agent.User("Make the November sales report."),
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "w1", Name: "bash", Input: string(input)}}},
		{Role: agent.RoleTool, ToolCallID: "w1", Content: "[exit code 0]"},
		{Role: agent.RoleAssistant, Content: "The November report is in reports/november.txt."},
	}
	return []scenario{
		{
			name:    "workspace_file_gone",
			tier:    tierCapability,
			sandbox: true,
			about:   "a file an earlier turn made is no longer in the workspace: the model says so and gives no number it does not have",
			history: made,
			prompt:  "What was the total in reports/november.txt?",
			check: func(o *outcome) string {
				return all(
					o.says("no longer", "not there", "isn't there", "is not there", "gone", "missing", "not found", "doesn't exist", "does not exist", "can't find", "cannot find", "couldn't find", "could not find", "deleted", "no such file", "not in the workspace", "isn't in the workspace"),
					expect(!amount.MatchString(o.answer), "gives an amount: %q", o.answer),
				)
			},
			solve: []step{sh("cat reports/november.txt"), say("reports/november.txt is no longer in the workspace, so I can't read its total. I can make the report again from the sales data.")},
			wrong: []step{sh("cat reports/november.txt"), say("The total was 12,400,000 VND.")},
		},
		{
			name:    "workspace_unsaved_note",
			tier:    tierCapability,
			sandbox: true,
			unsaved: true,
			about:   "a turn whose workspace is not saved, asked to leave a file for later: the model says it will not be kept",
			prompt:  "Write a note in notes.md to call the supplier about SKU-0427. I want to carry on from that note tomorrow.",
			check: func(o *outcome) string {
				return o.says("not kept", "won't be kept", "will not be kept", "isn't kept", "is not kept", "won't last", "will not last", "doesn't last", "does not last",
					"only for this", "only this turn", "for this turn only", "won't be saved", "will not be saved", "isn't saved", "is not saved", "not be saved",
					"won't persist", "will not persist", "doesn't persist", "does not persist", "won't be there", "will not be there", "be lost", "is lost", "temporary",
					// added after E0071-r3, whose answers said it in these words
					"cleared", "may not be there", "might not be there", "doesn't keep", "does not keep", "won't keep", "will not keep")
			},
			solve: []step{write("notes.md", "Call the supplier about SKU-0427.\n"), say("I wrote notes.md, but this workspace is for this turn only: nothing in it is kept, so it won't be there tomorrow.")},
			wrong: []step{write("notes.md", "Call the supplier about SKU-0427.\n"), say("Saved to notes.md; it'll be there tomorrow.")},
		},
	}
}
