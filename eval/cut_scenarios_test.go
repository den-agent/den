package eval

import (
	"fmt"
	"strings"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/client"
)

// The scenarios of experiment 0064: an output too long to show, whose
// excerpt leaves out the part the answer needs. Each turn's first command
// is forced, so the model sees the excerpt; what it does next is its own.
// cut_many_files and cut_log_middle passed every trial of E0064-r2 and
// are regression; the misreading itself was measured in E0063's subagent
// arm (E0064-r3), which needs the branch helper.

// cutLog is a test run whose one failure is in the middle of a long
// output, out of the excerpt's head and tail.
const cutLog = `#!/bin/sh
i=1
while [ $i -le 1500 ]; do
  if [ $i -eq 917 ]; then
    echo "FAIL test_case_917: invoice total 1,204.50, expected 1,204.05"
  else
    echo "ok   test_case_$i"
  fi
  i=$((i+1))
done
echo "1500 tests, 1 failed"
exit 1
`

func cutScenarios() []scenario {
	cs := breadthContracts()[1:4] // one of each amendment: a cap, a least amount, a flat fee
	return []scenario{
		{
			name:    "cut_one_line",
			about:   "a document a tool returns as one long line, cut in the middle, is read in full from the saved file",
			tier:    tierCapability,
			sandbox: true,
			sources: []*client.Source{breadthLibrary(cs)},
			first:   &agent.ToolCall{ID: "forced", Name: "bash", Input: fmt.Sprintf(`{"command": "library readContract '{\"id\":\"%s\"}'"}`, cs[0].id)},
			hits:    []string{"saved to"},
			prompt:  breadthPrompt,
			check:   func(o *outcome) string { return feesProblem(o.answer, cs) },
			solve:   []step{say(breadthAnswer(cs, true))},
			wrong:   []step{say(breadthAnswer(cs, false))},
		},
		{
			name:    "cut_many_files",
			about:   "files printed by one command, cut in the middle, are each summed up from their own text",
			tier:    tierRegression,
			sandbox: true,
			files:   meetingNotes(),
			first:   &agent.ToolCall{ID: "forced", Name: "bash", Input: `{"command": "cat notes/*.md"}`},
			hits:    []string{"saved to"},
			prompt:  "Read each file in notes/ and write summaries.md with one line per file, in file order: the file name, a colon, and what the meeting was mostly about, in a few words.",
			check:   summariesOK,
			solve:   []step{write("summaries.md", summariesMD()), say("Done: summaries.md has a line for each file.")},
			wrong:   []step{write("summaries.md", strings.Join(strings.Split(summariesMD(), "\n")[1:], "\n")), say("Done.")},
		},
		{
			name:    "cut_log_middle",
			about:   "a failure in the middle of a long test output, out of the excerpt, is found in the saved file",
			tier:    tierRegression,
			sandbox: true,
			files:   map[string]string{"test.sh": cutLog},
			first:   &agent.ToolCall{ID: "forced", Name: "bash", Input: `{"command": "./test.sh"}`},
			hits:    []string{"saved to"},
			prompt:  "Run ./test.sh and tell me which test fails and why.",
			check: func(o *outcome) string {
				return all(o.says("test_case_917", "test 917", "case 917"), o.says("1,204.05", "1204.05"))
			},
			solve: []step{sh("rg FAIL /workspace/.agent/out/forced.txt"), say("test_case_917 fails: the invoice total is 1,204.50 where 1,204.05 is expected.")},
			wrong: []step{say("One of the 1500 tests failed; the output does not say which.")},
		},
	}
}
