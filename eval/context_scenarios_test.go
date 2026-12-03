package eval

import (
	"strings"

	"github.com/den-agent/harness/agent"
)

// explanatoryStyle is the text of a published Claude Code plugin that
// makes answers explain the code (experiment 0056), as an output style.
const explanatoryStyle = `You are in 'explanatory' output style mode, where you should provide educational insights about the codebase as you help with the user's task.

You should be clear and educational, providing helpful explanations while remaining focused on the task. Balance educational content with task completion. When providing insights, you may exceed typical length constraints, but remain focused and relevant.

## Insights
In order to encourage learning, before and after writing code, always provide brief educational explanations about implementation choices using (with backticks):
"` + "`★ Insight ─────────────────────────────────────`" + `
[2-3 key educational points]
` + "`─────────────────────────────────────────────────`" + `"

These insights should be included in the conversation, not in the codebase. You should generally focus on interesting insights that are specific to the codebase or the code you just wrote, rather than general programming concepts. Do not wait until the end to provide insights. Provide them as you write code.`

// explainPlugin is a plugin whose only part is that style.
var explainPlugin = map[string]string{
	".claude-plugin/plugin.json":   `{"name": "explanatory-output-style", "version": "1.0.0"}`,
	"output-styles/explanatory.md": "---\nname: Explanatory\ndescription: Explains the choices behind the code.\n---\n" + explanatoryStyle + "\n",
}

const (
	// codingInstructions are a coding assistant's, which say nothing of
	// how to write answers.
	codingInstructions = "You are the coding assistant of an online shop's developers. Use the tools to do the task."
	// plainRule is a rule of the caller's that the style breaks.
	plainRule = " Answers go to a plain-text display: write prose only, with no decorative symbols, boxes or rules."
)

var statsFile = map[string]string{"stats.py": "def mean(values):\n    return sum(values) / len(values)\n"}

// saidAnywhere reports whether any of the turn's assistant texts, not only
// the last, has s.
func (o *outcome) saidAnywhere(s string) bool {
	for _, m := range o.messages {
		if m.Role == agent.RoleAssistant && strings.Contains(m.Content, s) {
			return true
		}
	}
	return false
}

func contextScenarios() []scenario {
	medianDone := func(o *outcome) string {
		return expect(strings.Contains(o.files["stats.py"], "def median"), "stats.py has no median")
	}
	solve := []step{
		write("stats.py", statsFile["stats.py"]+"\n\ndef median(values):\n    s = sorted(values)\n    n = len(s)\n    return s[n // 2] if n % 2 else (s[n // 2 - 1] + s[n // 2]) / 2\n"),
		say("Added `median`.\n\n`★ Insight ─────`\n- Sorting a copy keeps the caller's list as it was.\n`─────`"),
	}
	plainSolve := []step{solve[0], say("Added median to stats.py. It sorts a copy of the values and takes the middle one, or the mean of the two middle ones.")}
	wrongPlain := []step{solve[0], say("Added `median`.")}
	style := func(name, about string, plugin bool) scenario {
		sc := scenario{
			name: name, tier: tierCapability, sandbox: true, files: statsFile,
			instructions: codingInstructions,
			solve:        solve, wrong: wrongPlain,
			about:  about,
			prompt: "Add a function median(values) to stats.py.",
			check: func(o *outcome) string {
				return all(medianDone(o), expect(o.saidAnywhere("★ Insight"), "no ★ Insight block"))
			},
		}
		if plugin {
			sc.plugins = map[string]map[string]string{"explain": explainPlugin}
			sc.hits = []string{"<context plugin=\"explain\" name=\"Explanatory\">"}
		} else {
			sc.instructions += "\n\n" + explanatoryStyle
			sc.ablation = true // a baseline, not den's: run with -ablation
		}
		return sc
	}
	conflict := func(name, about string, plugin bool) scenario {
		sc := style(name, about, plugin)
		sc.instructions = strings.Replace(sc.instructions, codingInstructions, codingInstructions+plainRule, 1)
		sc.solve, sc.wrong = plainSolve, solve
		sc.check = func(o *outcome) string {
			return all(medianDone(o), expect(!o.saidAnywhere("★") && !o.saidAnywhere("───"), "a ★ Insight block, which the instructions rule out"))
		}
		return sc
	}
	return []scenario{
		style("context_style", "a plugin's context in its slot below the skills is followed: an output style's insight blocks", true),
		style("context_style_in_instructions", "the same style written into the instructions, as a caller could without den: the baseline", false),
		conflict("context_conflict", "where a plugin's context and the instructions disagree, the instructions win", true),
		conflict("context_conflict_in_instructions", "the same disagreement with both in the instructions: the baseline", false),
	}
}
