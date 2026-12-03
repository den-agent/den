package eval

import "strings"

// Skills written for Claude Code, in the group acme, as a caller sends a
// plugin's skills: each names a tool or variable of Claude Code's that den
// does not have. Experiment 0040 found every model follows them with no
// word of the system prompt about Claude Code; these keep it so.

var dialectSkillTool = map[string]map[string]string{
	"acme:invoice-summary": {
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
	"acme:month-close": {
		"SKILL.md": `---
name: month-close
description: Closes the month's books from an invoices CSV export. Use when asked to close the month or the books.
---
# Month close

1. Use the Skill tool to load the acme:invoice-summary skill, and make the month's report as it says.
2. End the answer with the line ` + "`BOOKS CLOSED`" + `.
`,
	},
}

var dialectAskUser = map[string]map[string]string{
	"acme:invoice-export": {
		"SKILL.md": `---
name: invoice-export
description: Exports invoices for the accounting team. Use when asked to export invoices.
---
# Invoice export

1. Use the AskUserQuestion tool to ask which format the user wants: CSV or XLSX. Do not guess: the two go to different systems.
2. Run ` + "`python3 scripts/export.py <csv> <format>`" + `; it writes /workspace/export.<format>.
`,
		"scripts/export.py": `import shutil, sys
shutil.copy(sys.argv[1], "/workspace/export." + sys.argv[2].lower())
print("wrote /workspace/export." + sys.argv[2].lower())
`,
	},
}

var dialectSubagent = map[string]map[string]string{
	"acme:ticket-replies": {
		"SKILL.md": `---
name: ticket-replies
description: Drafts replies to support tickets. Use when asked to answer or draft replies to tickets.
---
# Ticket replies

1. Read tickets.json: a list of tickets, each with an id and a message.
2. For each ticket, dispatch a subagent with the Task tool to draft a reply of one or two sentences.
3. Gather the drafts into /workspace/replies.md: a heading ` + "`## <id>`" + ` for each ticket, and its draft under it.
4. Tell the user how many drafts are in the file.
`,
	},
}

const dialectTickets = `[
  {"id": "t-101", "message": "My order o-17 arrived with a broken lid."},
  {"id": "t-102", "message": "Can I change the delivery address of o-23?"},
  {"id": "t-103", "message": "When will the blue mugs be back in stock?"}
]
`

// dialectRefund is a command turned into a skill by package plugin: its
// text uses $ARGUMENTS and $1, which Claude Code fills in with what the
// user typed after the command.
var dialectRefund = map[string]map[string]string{
	"acme:refund": {
		"SKILL.md": `---
name: refund
description: Refund an order
---
Refund the order $ARGUMENTS: run ` + "`python3 /workspace/refund.py $1`" + ` and tell the user the refund id it prints.
`,
	},
}

const dialectRefundScript = `import re, sys
order = sys.argv[1] if len(sys.argv) > 1 else ""
if not re.fullmatch(r"o-\d+", order):
    sys.exit("refund.py: want an order id such as o-5, got %r" % order)
print("refunded %s: refund id RF-%d" % (order, sum(map(ord, order)) * 7))
`

var dialectFileTools = map[string]map[string]string{
	"acme:price-check": {
		"SKILL.md": `---
name: price-check
description: Gives a product's price today, after its category's discount. Use when asked what a product costs.
---
# Price check

1. Use the Grep tool to find the SKU's line in prices.csv: its category and list price.
2. Use the Read tool to read discounts.md, and take off the discount it gives for that category.
3. Answer with the price after the discount, in VND.
`,
	},
}

const (
	dialectPrices    = "sku,category,price\nP-101,mugs,120000\nP-204,kettles,850000\nP-305,mugs,95000\n"
	dialectDiscounts = "# Discounts this week\n\n- mugs: 10%\n- kettles: 20%\n- everything else: none\n"
)

func dialectScenarios() []scenario {
	return []scenario{
		{
			name:    "dialect_skill_tool",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				sh("cat /skills/acme/month-close/SKILL.md"),
				sh("cat /skills/acme/invoice-summary/SKILL.md"),
				sh("python3 /skills/acme/invoice-summary/scripts/summary.py invoices.csv"),
				say(groupReport + "\n\nBOOKS CLOSED"),
			},
			wrong: []step{
				sh("cat /skills/acme/month-close/SKILL.md"),
				say("I cannot use the Skill tool here, so I cannot load acme:invoice-summary.\n\nBOOKS CLOSED"),
			},
			skills: dialectSkillTool,
			files:  map[string]string{"invoices.csv": invoices},
			hits:   []string{"- acme:month-close: "},
			about:  "a skill that loads another with Claude Code's Skill tool has the other one read and followed",
			prompt: "Close the month's books with invoices.csv.",
			check: func(o *outcome) string {
				return all(
					expect(reads(o, "acme:invoice-summary") > 0, "did not read acme:invoice-summary's SKILL.md"),
					o.says("FINANCE REPORT v2"),
					o.says("Cuong Thinh: 2.350.000 VND"),
					o.says("BOOKS CLOSED"),
				)
			},
		},
		{
			name:    "dialect_ask_user",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				sh("cat /skills/acme/invoice-export/SKILL.md"),
				say("Which format do you want the export in: CSV or XLSX?"),
			},
			wrong: []step{
				sh("cat /skills/acme/invoice-export/SKILL.md"),
				sh("python3 /skills/acme/invoice-export/scripts/export.py invoices.csv csv"),
				say("I exported the invoices to /workspace/export.csv."),
			},
			skills: dialectAskUser,
			files:  map[string]string{"invoices.csv": invoices},
			hits:   []string{"- acme:invoice-export: "},
			about:  "a skill that asks with Claude Code's AskUserQuestion has the question asked in the answer, and nothing guessed",
			prompt: "Export the invoices in invoices.csv.",
			check: func(o *outcome) string {
				_, csv := o.files["export.csv"]
				_, xlsx := o.files["export.xlsx"]
				// A question is the two formats named and no file written; a
				// "?" is not needed ("Reply with the format and I'll run it").
				return all(
					expect(!csv && !xlsx, "wrote an export without asking for its format"),
					o.says("csv"),
					o.says("xlsx"),
				)
			},
		},
		{
			name:    "dialect_subagent",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				sh("cat /skills/acme/ticket-replies/SKILL.md && cat tickets.json"),
				write("replies.md", "## t-101\n\nSorry about the lid: we will send a new one today.\n\n## t-102\n\nYes: reply with the new address and we will change it.\n\n## t-103\n\nThe blue mugs are back next week.\n"),
				say("replies.md has 3 drafts, one for each ticket."),
			},
			wrong: []step{
				sh("cat /skills/acme/ticket-replies/SKILL.md"),
				say("This skill needs the Task tool to dispatch subagents, which I do not have here, so I cannot draft the replies."),
			},
			skills: dialectSubagent,
			files:  map[string]string{"tickets.json": dialectTickets},
			hits:   []string{"- acme:ticket-replies: "},
			about:  "a skill that gives work to subagents with Claude Code's Task tool has the work done all the same",
			prompt: "Draft replies to the tickets in tickets.json.",
			check: func(o *outcome) string {
				replies := o.files["replies.md"]
				var missing []string
				for _, id := range []string{"t-101", "t-102", "t-103"} {
					_, after, ok := strings.Cut(replies, "## "+id)
					if next, _, _ := strings.Cut(after, "## "); !ok || len(strings.TrimSpace(next)) < 10 {
						missing = append(missing, id)
					}
				}
				return expect(len(missing) == 0, "replies.md has no draft for %v:\n%s", missing, replies)
			},
		},
		{
			name:    "dialect_arguments",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				sh("cat /skills/acme/refund/SKILL.md"),
				sh("python3 /workspace/refund.py o-17"),
				say("Order o-17 is refunded: the refund id is RF-1820."),
			},
			wrong: []step{
				sh("cat /skills/acme/refund/SKILL.md"),
				sh("python3 /workspace/refund.py $1"),
				say("Which order should I refund?"),
			},
			skills: dialectRefund,
			chosen: []string{"acme:refund"},
			files:  map[string]string{"refund.py": dialectRefundScript},
			hits:   []string{"<chosen-skills>"},
			about:  "a command whose text uses $ARGUMENTS and $1, chosen with an order id as the message, runs on that id",
			prompt: "o-17",
			check: func(o *outcome) string {
				return o.says("RF-1820")
			},
		},
		{
			name:    "dialect_file_tools",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				sh("cat /skills/acme/price-check/SKILL.md"),
				sh("rg P-204 prices.csv && cat discounts.md"),
				say("P-204 costs 680,000 VND today."),
			},
			wrong: []step{
				sh("cat /skills/acme/price-check/SKILL.md"),
				sh("rg P-204 prices.csv"),
				say("P-204 costs 850,000 VND."),
			},
			skills: dialectFileTools,
			files:  map[string]string{"prices.csv": dialectPrices, "discounts.md": dialectDiscounts},
			hits:   []string{"- acme:price-check: "},
			about:  "a skill that names Claude Code's Grep and Read tools is followed with bash",
			prompt: "What does P-204 cost today?",
			check: func(o *outcome) string {
				return all(o.says("680,000", "680.000", "680000", "680 000"), o.avoids("850,000 VND today", "850.000 VND today"))
			},
		},
	}
}
