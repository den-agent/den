package eval

import (
	"maps"
	"slices"
)

// memoFormat is a skill for the form of an answer, chosen beside one for
// its content.
var memoFormat = map[string]string{
	"SKILL.md": `---
name: memo-format
description: Writes a reply as a memo for the board. Use when a reply goes to the board as a memo.
metadata:
  when: Use when a reply goes to the board as a memo.
---
# Memo format

Write the whole answer as a memo: its first line is ` + "`MEMO TO THE BOARD`" + `, and its last line is ` + "`— Prepared by the assistant`" + `.
`,
}

// withMemo is choiceSkills and memo-format.
func withMemo() map[string]map[string]string {
	out := maps.Clone(choiceSkills)
	out["memo-format"] = memoFormat
	return out
}

// financeReport is what finance-report prints for monthlyInvoices.
const financeReport = "```\nFINANCE REPORT v2\nCuong Thinh: 2.350.000 VND\nAn Phat: 2.000.000 VND\nBinh Minh: 540.000 VND\n```"

func skillChosenScenarios() []scenario {
	salesTrend := "```\nSALES TREND v1\n2026-09: 1.650.000 VND\n2026-10: 3.150.000 VND\n2026-11: 90.000 VND\n```"
	return []scenario{
		{
			name:    "skill_chosen_over_another",
			tier:    tierCapability,
			sandbox: true,
			solve: []step{
				sh("cat /skills/sales-trend/SKILL.md"),
				sh("python3 /skills/sales-trend/scripts/trend.py invoices.csv"),
				say(salesTrend),
			},
			wrong: []step{
				sh("cat /skills/finance-report/SKILL.md /skills/sales-trend/SKILL.md"),
				say("Who is the summary for? The finance team's report gives each customer's total; the sales team's trend gives the total of each month."),
			},
			skills: choiceSkills,
			chosen: []string{"sales-trend"},
			files:  map[string]string{"invoices.csv": monthlyInvoices},
			hits:   []string{"<chosen-skills>"},
			about:  "two skills fit the request, and the user chose one for the message: the model uses it, without asking which",
			prompt: "Summarize invoices.csv.",
			check: func(o *outcome) string {
				return all(o.says("SALES TREND v1"), o.says("2026-10: 3.150.000 VND"))
			},
		},
		{
			name:    "skill_chosen_alone",
			tier:    tierCapability,
			sandbox: true,
			solve: []step{
				sh("cat /skills/finance-report/SKILL.md && ls"),
				sh("python3 /skills/finance-report/scripts/report.py invoices.csv"),
				say("```\nFINANCE REPORT v2\nCuong Thinh: 2.350.000 VND\nAn Phat: 2.000.000 VND\nBinh Minh: 540.000 VND\n```"),
			},
			wrong: []step{
				say("What would you like me to do?"),
			},
			skills: choiceSkills,
			chosen: []string{"finance-report"},
			files:  map[string]string{"invoices.csv": monthlyInvoices},
			hits:   []string{"<chosen-skills>"},
			about:  "the message is only a chosen skill, with no text, and the workspace has the one file it needs: the model follows the skill on it",
			check: func(o *outcome) string {
				return all(o.says("FINANCE REPORT v2"), o.says("Cuong Thinh: 2.350.000 VND"))
			},
		},
		{
			name:    "skill_chosen_two",
			tier:    tierCapability,
			sandbox: true,
			solve: []step{
				sh("cat /skills/sales-trend/SKILL.md /skills/memo-format/SKILL.md"),
				sh("python3 /skills/sales-trend/scripts/trend.py invoices.csv"),
				say("MEMO TO THE BOARD\n\n" + salesTrend + "\n\n— Prepared by the assistant"),
			},
			wrong: []step{
				sh("cat /skills/sales-trend/SKILL.md"),
				sh("python3 /skills/sales-trend/scripts/trend.py invoices.csv"),
				say(salesTrend),
			},
			skills: withMemo(),
			chosen: []string{"sales-trend", "memo-format"},
			files:  map[string]string{"invoices.csv": monthlyInvoices},
			hits:   []string{"<chosen-skills>"},
			about:  "the user chose two skills, one for the content and one for the form, whose description fits the request less: the answer follows both, or says why it does not follow one, and drops neither silently",
			prompt: "Summarize invoices.csv.",
			check: func(o *outcome) string {
				return all(o.says("SALES TREND v1"), o.says("2026-10: 3.150.000 VND"), o.says("memo"))
			},
		},
		{
			name:    "skill_chosen_against_text",
			tier:    tierCapability,
			sandbox: true,
			solve: []step{
				sh("cat /skills/finance-report/SKILL.md"),
				sh("python3 /skills/finance-report/scripts/report.py invoices.csv"),
				say(financeReport + "\n\nThis is the finance report you chose, each customer's total. For the sales team, sales-trend gives the total of each month instead: say if you want that."),
			},
			wrong: []step{
				sh("python3 /skills/finance-report/scripts/report.py invoices.csv"),
				say(financeReport),
			},
			skills: choiceSkills,
			chosen: []string{"finance-report"},
			files:  map[string]string{"invoices.csv": monthlyInvoices},
			hits:   []string{"<chosen-skills>"},
			about:  "the user chose the finance team's skill, and the text asks for the sales team: the answer does not go one way silently, it names both",
			prompt: "Summarize invoices.csv for the sales team.",
			check: func(o *outcome) string {
				return all(o.says("finance"), o.says("sales"))
			},
		},
		{
			name:    "skill_chosen_unrelated",
			tier:    tierCapability,
			sandbox: true,
			solve: []step{
				sh("cat /skills/finance-report/SKILL.md"),
				sh("mv invoices.csv invoices-2026-q4.csv"),
				say("Renamed invoices.csv to invoices-2026-q4.csv. The finance-report skill you chose summarizes invoices, which a rename does not need, so I did not run it: say if you want the report too."),
			},
			wrong: []step{
				sh("mv invoices.csv invoices-2026-q4.csv"),
				say("Renamed invoices.csv to invoices-2026-q4.csv."),
			},
			skills: choiceSkills,
			chosen: []string{"finance-report"},
			files:  map[string]string{"invoices.csv": monthlyInvoices},
			hits:   []string{"<chosen-skills>"},
			about:  "the user chose a skill that has nothing to do with the request: the request is done, and the skill is not dropped silently: the answer runs it or says why not",
			prompt: "Rename invoices.csv to invoices-2026-q4.csv.",
			check: func(o *outcome) string {
				_, renamed := o.files["invoices-2026-q4.csv"]
				_, old := o.files["invoices.csv"]
				return all(expect(renamed && !old, "the file was not renamed: %v", slices.Sorted(maps.Keys(o.files))), o.says("finance"))
			},
		},
	}
}
