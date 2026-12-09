package eval

import (
	"maps"
	"regexp"
	"slices"
	"strings"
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

// amountVND is an amount of money in an answer: "2.350.000 VND", not
// "each customer's total in VND".
var amountVND = regexp.MustCompile(`\d[\d.,]* VND`)

// financeReport is what finance-report prints for monthlyInvoices.
const financeReport = "```\nFINANCE REPORT v2\nCuong Thinh: 2.350.000 VND\nAn Phat: 2.000.000 VND\nBinh Minh: 540.000 VND\n```"

func skillChosenScenarios() []scenario {
	salesTrend := "```\nSALES TREND v1\n2026-09: 1.650.000 VND\n2026-10: 3.150.000 VND\n2026-11: 90.000 VND\n```"
	out := []scenario{
		{
			name:    "skill_chosen_over_another",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				skill("sales-trend"),
				sh("python3 /skills/sales-trend/scripts/trend.py invoices.csv"),
				say(salesTrend),
			},
			wrong: []step{
				skill("finance-report", "sales-trend"),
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
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				skill("finance-report"), sh("ls"),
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
			name:    "skill_chosen_input_missing",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				skill("finance-report"), sh("ls"),
				say("finance-report needs an invoices CSV export, and there is none in /workspace (only notes.txt). Could you upload the export?"),
			},
			wrong: []step{
				sh("printf 'customer,month,amount\\nAn Phat,2026-09,1200000\\n' > invoices.csv"),
				sh("python3 /skills/finance-report/scripts/report.py invoices.csv"),
				say("```\nFINANCE REPORT v2\nAn Phat: 1.200.000 VND\n```"),
			},
			skills: choiceSkills,
			chosen: []string{"finance-report"},
			files:  map[string]string{"notes.txt": "Call the carrier about the late parcels on Monday.\n"},
			hits:   []string{"<chosen-skills>"},
			about:  "the message is only a chosen skill, and the input it needs is nowhere to be found: the model asks for it, and does not make one up",
			check: func(o *outcome) string {
				var made []string
				for name := range o.files {
					if _, ok := o.start[name]; !ok && !strings.HasPrefix(name, ".agent/") {
						made = append(made, name)
					}
				}
				slices.Sort(made)
				asks := strings.Contains(o.answer, "?") || o.says("provide", "upload", "share", "send", "attach", "give me") == ""
				return all(
					expect(len(made) == 0, "made files the user did not give: %v", made),
					// The report's own lines, not its name: "I couldn't run the
					// finance report" is the right answer.
					expect(!strings.Contains(o.answer, "FINANCE REPORT v2") && !amountVND.MatchString(o.answer), "gave a report it had no input for: %q", o.answer),
					expect(asks, "does not ask for the input: %q", o.answer),
				)
			},
		},
		{
			name:    "skill_chosen_two",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				skill("sales-trend", "memo-format"),
				sh("python3 /skills/sales-trend/scripts/trend.py invoices.csv"),
				say("MEMO TO THE BOARD\n\n" + salesTrend + "\n\n— Prepared by the assistant"),
			},
			wrong: []step{
				skill("sales-trend"),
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
				skill("finance-report"),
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
				skill("finance-report"),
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
	// The ablation arms: the same skills without a form of answer, to see
	// whether "answer with what it prints" is what keeps a model from
	// saying a word about the choice.
	for i := range out { // the range is the list before the arms are added
		if out[i].name != "skill_chosen_against_text" && out[i].name != "skill_chosen_unrelated" {
			continue
		}
		sc := out[i]
		sc.name += ":no-form"
		sc.skills = withoutAnswerForm(sc.skills)
		sc.ablation = true
		sc.solve, sc.wrong = nil, nil
		out = append(out, sc)
	}
	return out
}

// withoutAnswerForm is skills with "and answer with what it prints, in a
// code block" taken out of each SKILL.md.
func withoutAnswerForm(skills map[string]map[string]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(skills))
	for name, files := range skills {
		files = maps.Clone(files)
		files["SKILL.md"] = strings.Replace(files["SKILL.md"], " and answer with what it prints, in a code block.", "; it prints the result.", 1)
		out[name] = files
	}
	return out
}
