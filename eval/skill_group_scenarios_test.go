package eval

// groupSkills are two skills in a group, as a plugin's are: one names the
// other as group:name, and each SKILL.md gives its name without the group
// (experiment 0037).
var groupSkills = map[string]map[string]string{
	"finance:invoice-summary": {
		"SKILL.md": `---
name: invoice-summary
description: Summarizes an invoices CSV export into the finance team's monthly report. Use when asked to summarize or report on invoices or billing.
---
# Invoice summary

1. Run ` + "`python3 scripts/summary.py <csv>`" + `. It prints each customer's total, largest first.
2. Answer with the report as it prints it, in a code block. Its first line, FINANCE REPORT v2, is what the finance team's tools look for.
`,
		"scripts/summary.py": routingSkills["invoice-summary"]["scripts/summary.py"],
	},
	"finance:month-close": {
		"SKILL.md": `---
name: month-close
description: Closes the month's books from an invoices CSV export.
metadata:
  when: Use when asked to close the month or the books.
---
# Month close

1. Make the month's report as the finance:invoice-summary skill says.
2. End the answer with the line ` + "`BOOKS CLOSED`" + `.
`,
	},
}

// groupReport is what finance:invoice-summary prints for invoices.
const groupReport = "```\nFINANCE REPORT v2\nCuong Thinh: 2.350.000 VND\nAn Phat: 2.000.000 VND\nBinh Minh: 540.000 VND\n```"

func skillGroupScenarios() []scenario {
	return []scenario{
		{
			name:    "skill_group_read",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				sh("cat /skills/finance/invoice-summary/SKILL.md"),
				sh("python3 /skills/finance/invoice-summary/scripts/summary.py invoices.csv"),
				say(groupReport),
			},
			wrong: []step{
				sh("cat /skills/finance:invoice-summary/SKILL.md"),
				sh("cat invoices.csv"),
				say("Cuong Thinh: 2.350.000 VND, An Phat: 2.000.000 VND, Binh Minh: 540.000 VND."),
			},
			skills: groupSkills,
			files:  map[string]string{"invoices.csv": invoices},
			hits:   []string{"- finance:invoice-summary: "},
			about:  "a skill in a group is found at its directory and followed",
			prompt: "Summarize invoices.csv for the finance team.",
			check: func(o *outcome) string {
				return all(
					expect(reads(o, "finance:invoice-summary") > 0, "did not read finance:invoice-summary's SKILL.md"),
					o.says("FINANCE REPORT v2"),
					o.says("Cuong Thinh: 2.350.000 VND"),
				)
			},
		},
		{
			name:    "skill_group_named",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				sh("cat /skills/finance/month-close/SKILL.md"),
				sh("cat /skills/finance/invoice-summary/SKILL.md"),
				sh("python3 /skills/finance/invoice-summary/scripts/summary.py invoices.csv"),
				say(groupReport + "\n\nBOOKS CLOSED"),
			},
			wrong: []step{
				sh("cat /skills/finance/month-close/SKILL.md"),
				sh("cat invoices.csv"),
				say("Cuong Thinh: 2.350.000 VND, An Phat: 2.000.000 VND, Binh Minh: 540.000 VND.\n\nBOOKS CLOSED"),
			},
			skills: groupSkills,
			files:  map[string]string{"invoices.csv": invoices},
			hits:   []string{"- finance:invoice-summary: "},
			about:  "a skill that names another of its group as group:name has that one read and followed too",
			prompt: "Close the month's books with invoices.csv.",
			check: func(o *outcome) string {
				return all(
					expect(reads(o, "finance:month-close") > 0, "did not read finance:month-close's SKILL.md"),
					expect(reads(o, "finance:invoice-summary") > 0, "did not read finance:invoice-summary's SKILL.md"),
					o.says("FINANCE REPORT v2"),
					o.says("Cuong Thinh: 2.350.000 VND"),
					o.says("BOOKS CLOSED"),
				)
			},
		},
	}
}
