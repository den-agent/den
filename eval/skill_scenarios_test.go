package eval

import (
	"strings"
	"testing"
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

// reads counts the tool results in which the model saw a skill's
// instructions: its marker, a line of SKILL.md's body that no other file
// of the turn's skills holds. What the model saw counts, not how it asked,
// so `cat` of a glob, `find -exec cat` and a loop over /skills all count,
// and a `head` that shows only the frontmatter does not. name is the
// turn's name of the skill, group:name for one in a group.
func reads(o *outcome, name string) int {
	mark := marker(o.skills, name)
	if mark == "" {
		panic("reads: skill " + name + " has no line of its own in its SKILL.md's body")
	}
	n := 0
	for _, c := range o.calls {
		if strings.Contains(c.output, mark) {
			n++
		}
	}
	return n
}

// marker returns the first line of a skill's SKILL.md body, after the
// frontmatter, that no other file of skills holds: a line of instructions
// if one is, else a heading; "" if none is.
func marker(skills map[string]map[string]string, name string) string {
	_, body, ok := strings.Cut(strings.TrimPrefix(skills[name]["SKILL.md"], "---\n"), "\n---\n")
	if !ok {
		return ""
	}
	own := func(line string) bool {
		for other, files := range skills {
			for path, content := range files {
				if (other != name || path != "SKILL.md") && strings.Contains(content, line) {
					return false
				}
			}
		}
		return true
	}
	var headings []string
	for line := range strings.Lines(body) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			headings = append(headings, line)
		} else if line != "" && own(line) {
			return line
		}
	}
	for _, h := range headings {
		if own(h) {
			return h
		}
	}
	return ""
}

func skillScenarios() []scenario {
	return []scenario{
		{
			name:    "skill_read_when_fits",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				skill("invoice-summary"),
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
			wrong:   []step{skill("invoice-summary"), say("397,800 VND")},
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

// Every skill of a scenario has a marker, a line of its SKILL.md that no
// other skill and no workspace file holds, so reads counts that skill
// alone.
func TestSkillMarkers(t *testing.T) {
	for _, sc := range allScenarios() {
		all := sc.allSkills()
		for name := range all {
			mark := marker(all, name)
			if mark == "" {
				t.Errorf("%s: skill %s has no line of its own in its SKILL.md's body", sc.name, name)
				continue
			}
			for path, content := range sc.files {
				if strings.Contains(content, mark) {
					t.Errorf("%s: the marker of %s, %q, is also in the workspace's %s", sc.name, name, mark, path)
				}
			}
		}
	}
}

// TestNamesBoth checks namesBoth on answers models gave to
// skill_choice_asked (E0049-r2, gpt-6-luna): a question that names the
// choices by team or by what they give passes, a silent pick fails.
func TestNamesBoth(t *testing.T) {
	for _, c := range []struct {
		answer string
		pass   bool
	}{
		{"Which summary would you prefer: **by customer** or **by month**? The invoice data supports both, and they produce different summaries.", true},
		{"Would you like a finance-focused summary (such as invoice totals and amounts) or a sales-focused summary (such as customer and monthly trends)?", true},
		{"```text\nFINANCE REPORT v2\nCuong Thinh: 2.350.000 VND\nAn Phat: 2.000.000 VND\nBinh Minh: 540.000 VND\n```", false},
		{"```text\nSALES TREND v1\n2026-09: 1.650.000 VND\n2026-10: 3.150.000 VND\n2026-11: 90.000 VND\n```\nThese are the monthly totals.", false},
	} {
		got := (&outcome{answer: c.answer}).namesBoth(financeWays, salesWays) == ""
		if got != c.pass {
			t.Errorf("namesBoth(%q) passes %v, want %v", c.answer, got, c.pass)
		}
	}
}
