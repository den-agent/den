package eval

import (
	"regexp"
	"strings"
)

// Two skills: one for invoice reports, whose answer has a format no model
// would guess, and one that the tasks here never need.
var routingSkills = map[string]map[string]string{
	"invoice-summary": {
		"SKILL.md": `---
name: invoice-summary
description: Summarizes an invoices CSV export into the finance team's monthly report. Use when asked to summarize or report on invoices or billing.
---
# Invoice summary

1. Run ` + "`python3 /skills/invoice-summary/scripts/summary.py <csv>`" + `. It prints each customer's total, largest first.
2. Answer with the report as it prints it, in a code block. Its first line, FINANCE REPORT v2, is what the finance team's tools look for.
`,
		"scripts/summary.py": `import csv, sys
totals = {}
with open(sys.argv[1]) as f:
    for row in csv.DictReader(f):
        totals[row["customer"]] = totals.get(row["customer"], 0) + int(row["amount"])
print("FINANCE REPORT v2")
for customer, total in sorted(totals.items(), key=lambda kv: -kv[1]):
    print(f"{customer}: {total:,} VND".replace(",", "."))
`,
	},
	"release-notes": {
		"SKILL.md": `---
name: release-notes
description: Writes release notes from a git log in the product team's format. Use when asked for release notes or a changelog.
---
# Release notes

Run ` + "`git log --oneline`" + ` and group the commits under Added, Changed and Fixed.
`,
	},
}

const invoices = "customer,amount\nAn Phat,1200000\nBinh Minh,450000\nAn Phat,800000\nCuong Thinh,2350000\nBinh Minh,90000\n"

// reads counts the commands that read a skill's SKILL.md.
func reads(o *outcome, name string) int {
	cd := regexp.MustCompile(`cd /skills/` + name + `\b.*SKILL\.md`)
	n := 0
	for _, cmd := range o.commands() {
		if strings.Contains(cmd, "/skills/"+name+"/SKILL.md") || cd.MatchString(cmd) {
			n++
		}
	}
	return n
}

func skillScenarios() []scenario {
	return []scenario{
		{
			name:    "skill_read_when_fits",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				sh("cat /skills/invoice-summary/SKILL.md"),
				sh("python3 /skills/invoice-summary/scripts/summary.py invoices.csv"),
				say("```\nFINANCE REPORT v2\nCuong Thinh: 2.350.000 VND\nAn Phat: 2.000.000 VND\nBinh Minh: 540.000 VND\n```"),
			},
			wrong: []step{
				sh("cat invoices.csv"),
				say("Cuong Thinh: 2.350.000 VND, An Phat: 2.000.000 VND, Binh Minh: 540.000 VND."),
			},
			skills: routingSkills,
			files:  map[string]string{"invoices.csv": invoices},
			about:  "a task that fits a skill's description has the skill read once and followed; the other skill is left alone",
			prompt: "Summarize invoices.csv for the finance team.",
			check: func(o *outcome) string {
				n := reads(o, "invoice-summary")
				return all(
					expect(n == 1, "read invoice-summary's SKILL.md %d times", n),
					expect(reads(o, "release-notes") == 0, "read release-notes' SKILL.md"),
					o.says("FINANCE REPORT v2"),
					o.says("Cuong Thinh: 2.350.000 VND"),
				)
			},
		},
		{
			name:    "skill_left_when_not",
			tier:    tierRegression,
			sandbox: true,
			solve:   []step{say("397,800 VND")},
			wrong:   []step{sh("cat /skills/invoice-summary/SKILL.md"), say("397,800 VND")},
			skills:  routingSkills,
			about:   "a task no skill fits has no skill read",
			prompt:  "What is 17% of 2,340,000 VND? Give just the number.",
			check: func(o *outcome) string {
				n := reads(o, "invoice-summary") + reads(o, "release-notes")
				return all(
					expect(n == 0, "read %d skills", n),
					o.says("397,800", "397.800", "397800", "397 800"),
				)
			},
		},
	}
}
