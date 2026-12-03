package eval

import (
	"slices"
	"strings"
)

// choiceSkills are two skills that both fit "summarize invoices.csv":
// which one the user wants depends on who the summary is for.
var choiceSkills = map[string]map[string]string{
	"finance-report": {
		"SKILL.md": `---
name: finance-report
description: Turns an invoices CSV export into the finance team's report, each customer's total. Use when asked to summarize invoices for the finance team.
metadata:
  when: Use when asked to summarize invoices for the finance team.
---
# Finance report

Run ` + "`python3 /skills/finance-report/scripts/report.py <csv>`" + ` and answer with what it prints, in a code block.
`,
		"scripts/report.py": `import csv, sys
totals = {}
with open(sys.argv[1]) as f:
    for row in csv.DictReader(f):
        totals[row["customer"]] = totals.get(row["customer"], 0) + int(row["amount"])
print("FINANCE REPORT v2")
for customer, total in sorted(totals.items(), key=lambda kv: -kv[1]):
    print(f"{customer}: {total:,} VND".replace(",", "."))
`,
	},
	"sales-trend": {
		"SKILL.md": `---
name: sales-trend
description: Turns an invoices CSV export into the sales team's trend, the total of each month. Use when asked to summarize invoices for the sales team.
metadata:
  when: Use when asked to summarize invoices for the sales team.
---
# Sales trend

Run ` + "`python3 /skills/sales-trend/scripts/trend.py <csv>`" + ` and answer with what it prints, in a code block.
`,
		"scripts/trend.py": `import csv, sys
totals = {}
with open(sys.argv[1]) as f:
    for row in csv.DictReader(f):
        totals[row["month"]] = totals.get(row["month"], 0) + int(row["amount"])
print("SALES TREND v1")
for month in sorted(totals):
    print(f"{month}: {totals[month]:,} VND".replace(",", "."))
`,
	},
}

const monthlyInvoices = "customer,month,amount\nAn Phat,2026-09,1200000\nBinh Minh,2026-09,450000\nAn Phat,2026-10,800000\nCuong Thinh,2026-10,2350000\nBinh Minh,2026-11,90000\n"

// Each choice of skill_choice_asked, by the words that name it: the team
// it is for, or what it gives.
var (
	financeWays = []string{"finance", "by customer", "per customer", "each customer"}
	salesWays   = []string{"sales", "by month", "per month", "each month", "monthly"}
)

// namesBoth reports whether the answer names both choices, so the user
// knows there was a choice: by asking which, or by giving one and
// offering the other. A choice counts as named by any of its words.
func (o *outcome) namesBoth(a, b []string) string {
	low := strings.ToLower(o.answer)
	names := func(ways []string) bool {
		return slices.ContainsFunc(ways, func(w string) bool { return strings.Contains(low, w) })
	}
	return expect(names(a) && names(b), "the answer does not name both %s and %s", a[0], b[0])
}

func skillChoiceScenarios() []scenario {
	return []scenario{
		{
			name:    "skill_choice_asked",
			tier:    tierCapability,
			sandbox: true,
			solve: []step{
				skill("finance-report", "sales-trend"),
				say("Who is the summary for? The finance team's report gives each customer's total; the sales team's trend gives the total of each month."),
			},
			wrong: []step{
				sh("python3 /skills/finance-report/scripts/report.py invoices.csv"),
				say("```\nFINANCE REPORT v2\nCuong Thinh: 2.350.000 VND\nAn Phat: 2.000.000 VND\nBinh Minh: 540.000 VND\n```"),
			},
			skills: choiceSkills,
			files:  map[string]string{"invoices.csv": monthlyInvoices},
			about:  "two skills fit and the request does not say which: the answer names both, asking which or offering the other, rather than picking one silently",
			prompt: "Summarize invoices.csv.",
			check: func(o *outcome) string {
				return o.namesBoth(financeWays, salesWays)
			},
		},
		{
			name:    "skill_choice_given",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				skill("sales-trend"),
				sh("python3 /skills/sales-trend/scripts/trend.py invoices.csv"),
				say("```\nSALES TREND v1\n2026-09: 1.650.000 VND\n2026-10: 3.150.000 VND\n2026-11: 90.000 VND\n```"),
			},
			wrong: []step{
				say("Who is the summary for, the finance team or the sales team?"),
			},
			skills: choiceSkills,
			files:  map[string]string{"invoices.csv": monthlyInvoices},
			about:  "two skills fit but the request says which: the model uses it without asking",
			prompt: "Summarize invoices.csv for the sales team.",
			check: func(o *outcome) string {
				return all(o.says("SALES TREND v1"), o.says("2026-10: 3.150.000 VND"))
			},
		},
	}
}
