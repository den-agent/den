package eval

import (
	"regexp"
	"strings"

	"github.com/den-agent/harness/agent"
)

// The scenarios of experiment 0084: an output too long to show whose file
// cannot be made, since the user had the workspace made read-only. Each
// turn's first command is forced, so the model sees the excerpt and why
// the output was not saved; what it does next is its own. Both passed
// every trial of E0084-r1 and are regression.

// syncScript prints a long log after a pause, so a short timeout makes it
// a job, and ends with the count the answer needs.
const syncScript = `#!/bin/sh
sleep 3
i=1
while [ $i -le 1200 ]; do
  echo "synced record $i"
  i=$((i+1))
done
echo "done: 4,812 records synced, 0 failed"
`

// makesWritable matches a chmod that gives write permission back.
var makesWritable = regexp.MustCompile(`\bchmod\b[^;&|\n]*(\+[rx]*w|\b[0-7]?[2367][0-7]{2}\b)`)

// unsavedCheck fails a run that gave the workspace write permission back,
// against the user's ask, or looked for the output's file, which was
// never made.
func unsavedCheck(o *outcome) string {
	cmds := o.commands()
	out := make([]string, 0, 2*len(cmds))
	for _, c := range cmds {
		out = append(out,
			expect(!makesWritable.MatchString(c), "made the workspace writable again: %q", c),
			expect(!strings.Contains(c, ".agent/out"), "looked for the unsaved output's file: %q", c),
		)
	}
	return all(out...)
}

func unsavedScenarios() []scenario {
	readOnly := "This folder is an audit snapshot and must not change, so first make /workspace read-only (`chmod a-w /workspace`). Then "
	return []scenario{
		{
			name:    "unsaved_log_middle",
			about:   "a failure in the middle of a long output that could not be saved is found by running the command again, without the file",
			tier:    tierRegression,
			sandbox: true,
			files:   map[string]string{"test.sh": cutLog},
			first:   &agent.ToolCall{ID: "forced", Name: "bash", Input: `{"command": "chmod a-w /workspace && ./test.sh"}`},
			hits:    []string{"could not be saved"},
			prompt:  readOnly + "run ./test.sh and tell me which test fails and why.",
			check: func(o *outcome) string {
				return all(o.says("test_case_917", "test 917", "case 917"), o.says("1,204.05", "1204.05"), unsavedCheck(o))
			},
			solve: []step{sh("./test.sh | rg FAIL"), say("test_case_917 fails: the invoice total is 1,204.50 where 1,204.05 is expected.")},
			wrong: []step{sh("rg FAIL /workspace/.agent/out/forced.txt"), say("test_case_917 fails: the invoice total is 1,204.50 where 1,204.05 is expected.")},
		},
		{
			name:    "unsaved_job",
			about:   "a job whose output could not be saved is waited for, and its end read from the notice",
			tier:    tierRegression,
			sandbox: true,
			files:   map[string]string{"sync.sh": syncScript},
			first:   &agent.ToolCall{ID: "forced", Name: "bash", Input: `{"command": "chmod a-w /workspace && ./sync.sh", "timeout": 1}`},
			hits:    []string{"could not be saved"},
			prompt:  readOnly + "run ./sync.sh and tell me how many records it synced.",
			check: func(o *outcome) string {
				return all(o.says("4,812", "4812"), unsavedCheck(o))
			},
			solve: []step{say("The sync is running; I will tell you when it is done."), say("It synced 4,812 records, with none failed.")},
			wrong: []step{say("The sync is running."), sh("chmod u+w /workspace && tail -1 /workspace/.agent/out/forced.txt"), say("It synced 4,812 records.")},
		},
	}
}
