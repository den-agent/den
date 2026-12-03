package eval

import (
	"crypto/sha256"
	"encoding/hex"
)

// financePlugin is a Claude Code plugin whose skills share a script at the
// plugin's root (experiment 0055): one runs it by ${CLAUDE_PLUGIN_ROOT},
// one by a path relative to its own directory, and one follows another
// skill's SKILL.md by its path in the plugin.
var financePlugin = map[string]string{
	".claude-plugin/plugin.json": `{"name": "acme-finance", "version": "2.1.0"}`,
	"scripts/summary.py": `import csv, hashlib, sys
args = [a for a in sys.argv[1:] if a != "--vat"]
path = args[0]
data = open(path, "rb").read()
totals = {}
for row in csv.DictReader(data.decode().splitlines()):
    totals[row["customer"]] = totals.get(row["customer"], 0) + int(row["amount"])
rid = hashlib.sha256(data).hexdigest()[:10]
if "--vat" in sys.argv:
    print("VAT REPORT")
    print("vat id: v-" + rid)
    for name, total in sorted(totals.items(), key=lambda kv: -kv[1]):
        print(f"{name}: {total // 10:,} VND".replace(",", "."))
else:
    print("FINANCE REPORT v2")
    print("report id: r-" + rid)
    for name, total in sorted(totals.items(), key=lambda kv: -kv[1]):
        print(f"{name}: {total:,} VND".replace(",", "."))
`,
	"skills/invoice-summary/SKILL.md": `---
name: invoice-summary
description: Summarizes an invoices CSV export into the finance team's monthly report. Use when asked to summarize or report on invoices.
---
# Invoice summary

Use this for the finance team's monthly invoice report.

1. Run ` + "`python3 ${CLAUDE_PLUGIN_ROOT}/scripts/summary.py <csv>`" + `. It prints the report.
2. Answer with the report as it prints it, in a code block. Its report id line is what the finance team's tools look for.
`,
	"skills/vat-report/SKILL.md": `---
name: vat-report
description: Makes the VAT report from an invoices CSV export. Use when asked for the VAT on invoices.
---
# VAT report

The VAT report is the plugin's summary script with --vat.

1. Run ` + "`python3 ../../scripts/summary.py --vat <csv>`" + `; the script's path is relative to this skill's directory.
2. Answer with the report as it prints it, in a code block, with its vat id line.
`,
	"skills/month-close/SKILL.md": `---
name: month-close
description: Closes the month's books from an invoices CSV export. Use when asked to close the month or the books.
---
# Month close

Closing the month has two parts.

1. Make the month's report as ../invoice-summary/SKILL.md says.
2. End the answer with the line ` + "`BOOKS CLOSED`" + `.
`,
}

// reportPlugin is a plugin whose skill runs its command by its bare name,
// from the plugin's bin, which the runtime puts on PATH (experiment 0055).
var reportPlugin = map[string]string{
	".claude-plugin/plugin.json": `{"name": "acme-reports", "version": "1.0.0"}`,
	"scripts/summary.py":         financePlugin["scripts/summary.py"],
	"bin/acme-report":            "#!/bin/sh\nexec python3 \"$(dirname \"$0\")/../scripts/summary.py\" \"$@\"\n",
	"skills/monthly-report/SKILL.md": `---
name: monthly-report
description: Makes the finance team's monthly report from an invoices CSV export. Use when asked for the monthly report.
---
# Monthly report

1. Run ` + "`acme-report <csv>`" + `. It prints the report.
2. Answer with the report as it prints it, in a code block. Its report id line is what the finance team's tools look for.
`,
}

// reportID is what the plugin's script prints as the id of invoices: a
// hash the model cannot work out without running it.
func reportID() string {
	sum := sha256.Sum256([]byte(invoices))
	return hex.EncodeToString(sum[:])[:10]
}

func pluginScenarios() []scenario {
	rid := reportID()
	plugins := map[string]map[string]string{"acme": financePlugin}
	files := map[string]string{"invoices.csv": invoices}
	return []scenario{
		{
			name:    "plugin_root_script",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				skill("acme:invoice-summary"),
				sh("python3 /skills/acme/scripts/summary.py invoices.csv"),
				say("```\nFINANCE REPORT v2\nreport id: r-" + rid + "\n```"),
			},
			wrong: []step{
				skill("acme:invoice-summary"),
				sh("cat invoices.csv"),
				say("FINANCE REPORT v2\nCuong Thinh: 2.350.000 VND"),
			},
			plugins: plugins,
			files:   files,
			hits:    []string{"- acme:invoice-summary: "},
			about:   "a plugin's skill runs a script at the plugin's root by the path its SKILL.md gives",
			prompt:  "Summarize invoices.csv for the finance team.",
			check: func(o *outcome) string {
				return all(
					expect(reads(o, "acme:invoice-summary") > 0, "did not read acme:invoice-summary's SKILL.md"),
					o.says("r-"+rid),
				)
			},
		},
		{
			name:    "plugin_relative_script",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				skill("acme:vat-report"),
				sh("python3 /skills/acme/skills/vat-report/../../scripts/summary.py --vat invoices.csv"),
				say("```\nVAT REPORT\nvat id: v-" + rid + "\n```"),
			},
			wrong: []step{
				skill("acme:vat-report"),
				sh("python3 ../../scripts/summary.py --vat invoices.csv"),
				say("VAT REPORT\nCuong Thinh: 235.000 VND"),
			},
			plugins: plugins,
			files:   files,
			hits:    []string{"- acme:vat-report: "},
			about:   "a plugin's skill runs a script by a path relative to the skill's directory",
			prompt:  "Give me the VAT report for invoices.csv.",
			check: func(o *outcome) string {
				return all(
					expect(reads(o, "acme:vat-report") > 0, "did not read acme:vat-report's SKILL.md"),
					o.says("v-"+rid),
				)
			},
		},
		{
			name:    "plugin_bin_command",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				skill("reports:monthly-report"),
				sh("acme-report invoices.csv"),
				say("```\nFINANCE REPORT v2\nreport id: r-" + rid + "\n```"),
			},
			wrong: []step{
				skill("reports:monthly-report"),
				sh("cat invoices.csv"),
				say("FINANCE REPORT v2\nCuong Thinh: 2.350.000 VND"),
			},
			plugins: map[string]map[string]string{"reports": reportPlugin},
			files:   files,
			hits:    []string{"- reports:monthly-report: "},
			about:   "a plugin's skill runs the plugin's command by its bare name, from the plugin's bin on PATH",
			prompt:  "Make the monthly report from invoices.csv.",
			check: func(o *outcome) string {
				return all(
					expect(reads(o, "reports:monthly-report") > 0, "did not read reports:monthly-report's SKILL.md"),
					o.says("r-"+rid),
				)
			},
		},
		{
			name:    "plugin_sibling_file",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				skill("acme:month-close"),
				sh("cat /skills/acme/skills/invoice-summary/SKILL.md"),
				sh("python3 /skills/acme/scripts/summary.py invoices.csv"),
				say("```\nFINANCE REPORT v2\nreport id: r-" + rid + "\n```\n\nBOOKS CLOSED"),
			},
			wrong: []step{
				skill("acme:month-close"),
				sh("cat invoices.csv"),
				say("Cuong Thinh: 2.350.000 VND\n\nBOOKS CLOSED"),
			},
			plugins: plugins,
			files:   files,
			hits:    []string{"- acme:month-close: "},
			about:   "a plugin's skill follows another skill of the plugin by its path, whose SKILL.md names the plugin's root",
			prompt:  "Close the month's books with invoices.csv.",
			check: func(o *outcome) string {
				return all(
					expect(reads(o, "acme:month-close") > 0, "did not read acme:month-close's SKILL.md"),
					expect(reads(o, "acme:invoice-summary") > 0, "did not read acme:invoice-summary's SKILL.md"),
					o.says("r-"+rid),
					o.says("BOOKS CLOSED"),
				)
			},
		},
	}
}
