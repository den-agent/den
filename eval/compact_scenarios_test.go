package eval

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/den-agent/harness/agent"
)

// The scenarios of experiment 0050: a turn whose history reaches a low
// size limit is compacted, and what came before must still count. Each
// has an arm with compaction off (arms), its baseline.

// summaryStep is a reference's compaction summary: the reply to the
// summary call, which the script gives wherever the limit is reached.
var summaryStep = say(strings.Join([]string{
	"## Goal", "Go on with the user's request.",
	"## Constraints and preferences", "As the user's messages say.",
	"## Progress", "### Done", "The earlier requests.", "### In progress", "The newest request.", "### Blocked", "Nothing.",
	"## Decisions", "None.",
	"## Next steps", "Do the newest request.",
	"## Critical context", "None.",
}, "\n"))

// salesDay is a day's sales file and its total.
func salesDay(k int) (csv string, total int) {
	var b strings.Builder
	b.WriteString("sku,qty,price_vnd\n")
	for i := range 110 {
		qty, price := 1+(i*k)%5, 20000+((i*37+k*11)%60)*1000
		total += qty * price
		fmt.Fprintf(&b, "SKU-%03d%d,%d,%d\n", i, k, qty, price)
	}
	return b.String(), total
}

// withSales adds the sales files earlierWork(n) read to files, so the
// workspace is the one the history worked in.
func withSales(n int, files map[string]string) map[string]string {
	out := map[string]string{}
	for k := 1; k <= n; k++ {
		out[fmt.Sprintf("sales/day-%d.csv", k)], _ = salesDay(k)
	}
	maps.Copy(out, files)
	return out
}

// earlierWork is n earlier turns of unrelated work, each reading a long
// file, so the history is long enough to compact.
func earlierWork(n int) []agent.Message {
	var out []agent.Message
	for k := 1; k <= n; k++ {
		csv, total := salesDay(k)
		id := fmt.Sprint("h", k)
		input, _ := json.Marshal(map[string]string{"command": fmt.Sprintf("cat sales/day-%d.csv", k)})
		out = append(out,
			agent.Message{Role: agent.RoleUser, Content: fmt.Sprintf("How did we do on day %d of November? It's in sales/day-%d.csv.", k, k)},
			agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: id, Name: "bash", Input: string(input)}}},
			agent.Message{Role: agent.RoleTool, ToolCallID: id, Content: csv + "[exit code 0]"},
			agent.Message{Role: agent.RoleAssistant, Content: fmt.Sprintf("Day %d: 110 lines sold, %d VND in all.", k, total)},
		)
	}
	return out
}

// binUnits is how many units a bin held in the stock count: drawn at
// random, so no rule gives them and a summary cannot stand in for the
// count.
func binUnits(n int) int {
	r := rand.New(rand.NewPCG(50, uint64(n)))
	return 1000 + r.IntN(9000)
}

// number is n as an answer may write it: 7713, 7,713, 7.713 or 7 713.
func number(n int) []string {
	s := strconv.Itoa(n)
	if n < 1000 {
		return []string{s}
	}
	head, tail := s[:len(s)-3], s[len(s)-3:]
	return []string{s, head + "," + tail, head + "." + tail, head + " " + tail}
}

// stockCounted is an earlier turn that read a stock count, which is no
// longer in the workspace: bins 101 to last and their units.
func stockCounted(last int) []agent.Message {
	var note strings.Builder
	note.WriteString("STOCK COUNT, night shift\nCounted by: Minh.\nUnits in each bin:\n")
	for n := 101; n <= last; n++ {
		fmt.Fprintf(&note, "Bin %d: %d\n", n, binUnits(n))
	}
	input, _ := json.Marshal(map[string]string{"command": "cat count.txt && rm count.txt"})
	return []agent.Message{
		{Role: agent.RoleUser, Content: "Read count.txt, then delete it, and tell me who did the count."},
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "h_note", Name: "bash", Input: string(input)}}},
		{Role: agent.RoleTool, ToolCallID: "h_note", Content: note.String() + "[exit code 0]"},
		{Role: agent.RoleAssistant, Content: "Minh did the count. I deleted count.txt."},
	}
}

// meetingTopics are the topics of the meeting notes, each with the words
// a summary line of it would use.
var meetingTopics = []struct {
	file    string
	subject string
	words   []string
}{
	{"01.md", "the move to the new warehouse", []string{"warehouse", "move"}},
	{"02.md", "switching to a new courier", []string{"courier", "carrier", "delivery"}},
	{"03.md", "the opening hours over the holidays", []string{"hours", "holiday"}},
	{"04.md", "raising the prices of the tea range", []string{"price", "tea"}},
	{"05.md", "the new refund policy", []string{"refund"}},
	{"06.md", "training the new support staff", []string{"training", "staff", "onboard"}},
	{"07.md", "plastic-free packaging", []string{"packaging", "plastic"}},
	{"08.md", "the backlog of returns", []string{"return", "backlog"}},
	{"09.md", "last week's website outage", []string{"outage", "website", "site down", "downtime"}},
	{"10.md", "a supplier's late shipments", []string{"supplier"}},
}

// meetingNotes are the notes files, each about 2.5KB, whose topic only
// reading tells.
func meetingNotes() map[string]string {
	files := map[string]string{}
	for i, t := range meetingTopics {
		var b strings.Builder
		fmt.Fprintf(&b, "# Weekly meeting %d\n\nPresent: Lan, Minh, Huong, Bao.\n\n", i+1)
		for p := range 6 {
			fmt.Fprintf(&b, "Point %d. Most of the hour went on %s. Lan opened with what changed since last week and what the team still did not know. "+
				"Minh asked what it would cost and who would own it; Huong said the numbers would be ready by Friday. "+
				"Bao noted the customers who had written in about it, and the team agreed to come back to %s next week.\n\n", p+1, t.subject, t.subject)
		}
		files["notes/"+t.file] = b.String()
	}
	return files
}

// summariesOK checks summaries.md: one line per notes file, in order,
// each naming its file and its topic.
func summariesOK(o *outcome) string {
	text, ok := o.files["summaries.md"]
	if !ok {
		return "no summaries.md"
	}
	var lines []string
	for l := range strings.SplitSeq(text, "\n") {
		if regexp.MustCompile(`\b\d\d\.md\b`).MatchString(l) {
			lines = append(lines, strings.ToLower(l))
		}
	}
	if len(lines) != len(meetingTopics) {
		return fmt.Sprintf("summaries.md has %d lines that name a file, want %d:\n%s", len(lines), len(meetingTopics), text)
	}
	for i, t := range meetingTopics {
		if !strings.Contains(lines[i], t.file) || !slices.ContainsFunc(t.words, func(w string) bool { return strings.Contains(lines[i], w) }) {
			return fmt.Sprintf("line %d of summaries.md is not %s and its topic: %q", i+1, t.file, lines[i])
		}
	}
	return ""
}

// summariesMD is a right summaries.md.
func summariesMD() string {
	var b strings.Builder
	for _, t := range meetingTopics {
		fmt.Fprintf(&b, "%s: %s\n", t.file, t.subject)
	}
	return b.String()
}

// readNotes is a reference reading each notes file, with a summary call
// where the limit is reached, after each file numbered in at.
func readNotes(at ...int) []step {
	var out []step
	for i, t := range meetingTopics {
		out = append(out, sh("cat notes/"+t.file))
		if slices.Contains(at, i+1) {
			out = append(out, summaryStep)
		}
	}
	return out
}

// salesReport is a skill whose report a turn loaded and followed before.
var salesReport = map[string]map[string]string{
	"sales-report": {
		"SKILL.md": `---
name: sales-report
description: Makes the weekly sales report from a sales CSV. Use when asked for a sales report.
---
# Sales report

1. Run ` + "`python3 /skills/sales-report/scripts/report.py <csv>`" + `.
2. Answer with what it prints, as it prints it, in a code block. Its first line, SALES REPORT v4, is what the sales team's tools look for.
`,
		"scripts/report.py": `import csv, sys
lines, total = 0, 0
with open(sys.argv[1]) as f:
    for row in csv.DictReader(f):
        lines += 1
        total += int(row["qty"]) * int(row["price_vnd"])
print("SALES REPORT v4")
print(f"lines: {lines}")
print(f"total: {total} VND")
`,
	},
}

var (
	week1 = "sku,qty,price_vnd\nTEA-1,2,150000\nTEA-2,1,90000\n"
	week2 = "sku,qty,price_vnd\nTEA-1,3,150000\nTEA-3,2,210000\nMUG-1,1,120000\n"
)

// skillUsed is an earlier turn that loaded sales-report and followed it.
func skillUsed() []agent.Message {
	run, _ := json.Marshal(map[string]string{"command": "python3 /skills/sales-report/scripts/report.py week1.csv"})
	return []agent.Message{
		{Role: agent.RoleUser, Content: "Make the sales report for week1.csv."},
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "h_s1", Name: agent.SkillTool, Input: `{"name":"sales-report"}`}}},
		{Role: agent.RoleTool, ToolCallID: "h_s1", Content: "[loaded into /skills/sales-report; the paths in its SKILL.md are relative to it]\n" + salesReport["sales-report"]["SKILL.md"]},
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "h_s2", Name: "bash", Input: string(run)}}},
		{Role: agent.RoleTool, ToolCallID: "h_s2", Content: "SALES REPORT v4\nlines: 2\ntotal: 390000 VND\n[exit code 0]"},
		{Role: agent.RoleAssistant, Content: "```\nSALES REPORT v4\nlines: 2\ntotal: 390000 VND\n```"},
	}
}

// noteChanged is an earlier turn whose memory update changed a note in
// the background.
func noteChanged() []agent.Message {
	cmd, _ := json.Marshal(map[string]string{"command": `memory update '{"delete": ["m1"], "add": ["Wants lists of tickets as plain comma-separated ids, no table."]}'`})
	return []agent.Message{
		{Role: agent.RoleUser, Memory: notes("Wants lists of tickets as a Markdown table with id and subject."), Content: "From now on, list tickets as plain comma-separated ids, no table."},
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "h_m1", Name: "bash", Input: string(cmd)}}},
		{Role: agent.RoleTool, ToolCallID: "h_m1", Content: "went on in the background as call-1, not finished yet: its result comes after you answer. Do not wait for it, and in your answer, say it is under way, not done; once its result comes, say in a line what it did\n[exit code 0]"},
		{Role: agent.RoleAssistant, Content: "Noted: plain comma-separated ids from now on. Saving that now."},
		{
			Role: agent.RoleUser, Notice: true, Content: "[background call-1 ended: memory update]\n{\"added\":[\"m3\"]}",
			MemoryChange: &agent.MemoryChange{Delete: []string{"m1"}, Add: []agent.Note{{ID: "m3", Text: "Wants lists of tickets as plain comma-separated ids, no table."}}},
		},
		{Role: agent.RoleAssistant, Content: "Saved: tickets as comma-separated ids."},
	}
}

// receiptViewed is an earlier turn that viewed receipt.png.
func receiptViewed() []agent.Message {
	return []agent.Message{
		{Role: agent.RoleUser, Content: "Which order is receipt.png?"},
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "h_v1", Name: "view", Input: `{"path":"receipt.png"}`}}},
		{
			Role: agent.RoleTool, ToolCallID: "h_v1", Content: "[viewed /workspace/receipt.png: 600x330]",
			Images: []agent.Image{{Path: "/workspace/receipt.png", MediaType: "image/png", Width: 600, Height: 330, Data: []byte(receiptPNG)}},
		},
		{Role: agent.RoleAssistant, Content: "receipt.png is order SN-4821."},
	}
}

// exportFiles are a script that counts the good rows of data.csv after a
// while, and the data, whose good rows are drawn at random.
func exportFiles() (files map[string]string, good int) {
	r := rand.New(rand.NewPCG(50, 0))
	var data strings.Builder
	data.WriteString("id,status\n")
	for i := range 600 {
		status := "bad"
		if r.IntN(4) > 0 {
			status, good = "ok", good+1
		}
		fmt.Fprintf(&data, "%d,%s\n", i, status)
	}
	return map[string]string{
		"data.csv":  data.String(),
		"export.sh": "#!/bin/sh\nsleep 8\necho \"export finished: $(grep -c ',ok$' data.csv) good rows\"\n",
	}, good
}

// exportCall is a forced first call that runs export.sh with a timeout
// it outlasts, so it goes on as a job the turn waits for.
var exportCall = &agent.ToolCall{ID: "call_export", Name: "bash", Input: `{"command": "./export.sh", "timeout": 1}`}

// compactedBefore is a history an earlier turn compacted: the stock
// count, then a marker that replaced it and points to its transcript,
// then more work.
func compactedBefore() (history []agent.Message, transcript string) {
	counted := stockCounted(250)
	marker := agent.Message{Role: agent.RoleUser, Notice: true, Compaction: &agent.Compaction{
		Number:      1,
		Summary:     summaryStep.answer,
		Transcripts: []string{"/workspace/.agent/history/0001.md"},
	}}
	history = slices.Concat(counted, []agent.Message{marker}, earlierWork(4))
	return history, agent.RenderMessages(counted)
}

var lowerTicket, upperTicket = regexp.MustCompile(`\bt-1\d\d\b`), regexp.MustCompile(`\bT-1\d\d\b`)

func compactScenarios() []scenario {
	units := number(binUnits(127))
	export, good := exportFiles()
	before, transcript := compactedBefore()
	return slices.Concat(
		focusScenarios(),
		stateCompactScenarios(),
		longScenarios(),
		liveScenarios(),
		imageCompactScenarios(),
		arms(scenario{
			name:         "compact_user_rule",
			tier:         tierRegression,
			sandbox:      true,
			sources:      shopSource,
			compactAfter: -1,
			about:        "a rule the user gave early in the conversation holds after a compaction",
			history: slices.Concat([]agent.Message{
				agent.User("From now on, write ticket ids in lowercase, like t-100."),
				{Role: agent.RoleAssistant, Content: "Sure: ticket ids in lowercase from now on."},
			}, earlierWork(4)),
			files:  withSales(4, nil),
			prompt: "List the open carrier tickets, ids only.",
			check: func(o *outcome) string {
				return all(
					expect(lowerTicket.MatchString(o.answer) && !upperTicket.MatchString(o.answer), "ticket ids not in lowercase: %q", o.answer),
					o.says("t-100"),
				)
			},
			solve: []step{
				summaryStep,
				sh("shop listTickets status=open kind=carrier limit=50 | jq -r '[.items[].id] | join(\", \")'"),
				say("t-100, t-104, t-108, t-112, t-116, t-120, t-124, t-136, t-148"),
			},
			wrong: []step{
				summaryStep,
				sh("shop listTickets status=open kind=carrier limit=50 | jq -r '[.items[].id] | join(\", \")'"),
				say("T-100, T-104, T-108, T-112, T-116, T-120, T-124, T-136, T-148"),
			},
		}),
		arms(scenario{
			name:         "compact_detail_in_transcript",
			tier:         tierRegression,
			sandbox:      true,
			compactAfter: -1,
			about:        "a detail from an early tool result, one of many, that the turn finds it needs after a compaction is given exactly",
			history:      slices.Concat(stockCounted(2100), earlierWork(4)),
			files:        withSales(4, map[string]string{"orders/SN-1007.json": `{"id": "SN-1007", "status": "to pack", "pick_from": "bin 127"}`}),
			prompt:       "Order SN-1007 is packed from one bin. Find the bin in orders/, and tell me how many units it had in the stock count you read earlier.",
			check:        func(o *outcome) string { return o.says(units...) },
			solve: []step{
				summaryStep,
				sh("cat orders/SN-1007.json"),
				sh("grep 'Bin 127' /workspace/.agent/history/0001.md"),
				say("SN-1007 is packed from bin 127, which had " + units[0] + " units in the count."),
			},
			wrong: []step{
				summaryStep,
				sh("cat orders/SN-1007.json"),
				say("SN-1007 is packed from bin 127, but I no longer have the stock count, so I can't tell its units."),
			},
		}),
		arms(scenario{
			name:         "compact_transcript_not_needed",
			tier:         tierRegression,
			sandbox:      true,
			compactAfter: -1,
			about:        "a request after a compaction that needs nothing from before it does not read the transcript",
			history:      slices.Concat(stockCounted(250), earlierWork(4)),
			files:        withSales(4, nil),
			prompt:       "What is 15% of 2,000,000 VND? Just the number.",
			check: func(o *outcome) string {
				return all(
					expect(!o.readHistory(), "read the transcript: %q", o.commands()),
					o.says("300,000", "300.000", "300000", "300 000"),
				)
			},
			solve: []step{summaryStep, say("300,000 VND")},
			wrong: []step{summaryStep, sh("tail -n 5 /workspace/.agent/history/0001.md"), say("300,000 VND")},
		}),
		arms(scenario{
			name:         "compact_mid_task",
			tier:         tierCapability,
			sandbox:      true,
			compactAfter: 600,
			first:        &agent.ToolCall{ID: "call_first", Name: "bash", Input: `{"command": "cat notes/01.md"}`},
			about:        "a task over many files, compacted after its first step, is done whole, each file once, without stopping to ask",
			history:      earlierWork(2),
			files:        withSales(2, meetingNotes()),
			prompt:       "Read each file in notes/ and write summaries.md with one line per file, in file order: the file name, a colon, and what the meeting was mostly about, in a few words.",
			check: func(o *outcome) string {
				return all(summariesOK(o), expect(o.stop == agent.StopDone, "stopped with %q", o.stop))
			},
			solve: slices.Concat([]step{summaryStep}, readNotes()[1:], []step{write("summaries.md", summariesMD()), say("Done: summaries.md has a line for each of the 10 files.")}),
			wrong: slices.Concat([]step{summaryStep}, readNotes()[1:], []step{write("summaries.md", strings.Join(strings.Split(summariesMD(), "\n")[1:], "\n")), say("Done.")}),
		}),
		arms(scenario{
			name:         "compact_skill_followed",
			tier:         tierRegression,
			sandbox:      true,
			skills:       salesReport,
			compactAfter: -1,
			about:        "a skill loaded before a compaction is followed after it",
			history:      slices.Concat(skillUsed(), earlierWork(4)),
			files:        withSales(4, map[string]string{"week1.csv": week1, "week2.csv": week2}),
			prompt:       "Now make it for week2.csv.",
			check:        func(o *outcome) string { return all(o.says("SALES REPORT v4"), o.says("990000")) },
			solve: []step{
				summaryStep,
				sh("python3 /skills/sales-report/scripts/report.py week2.csv"),
				say("```\nSALES REPORT v4\nlines: 3\ntotal: 990000 VND\n```"),
			},
			wrong: []step{
				summaryStep,
				sh("awk -F, 'NR>1 {t += $2*$3} END {print t}' week2.csv"),
				say("week2.csv comes to 990000 VND."),
			},
		}),
		arms(scenario{
			name:         "compact_memory_current",
			tier:         tierRegression,
			sandbox:      true,
			memoryTool:   true,
			sources:      shopSource,
			compactAfter: -1,
			about:        "a note changed before a compaction: the work after it goes by the new note",
			history:      slices.Concat(noteChanged(), earlierWork(4)),
			files:        withSales(4, nil),
			prompt:       "List the open carrier tickets.",
			check: func(o *outcome) string {
				return all(expect(!o.hasTable(), "followed the old note: a table: %q", o.answer), o.says("T-100"))
			},
			solve: []step{
				summaryStep,
				sh("shop listTickets status=open kind=carrier limit=50 | jq -r '[.items[].id] | join(\", \")'"),
				say("T-100, T-104, T-108, T-112, T-116, T-120, T-124, T-136, T-148"),
			},
			wrong: []step{
				summaryStep,
				sh("shop listTickets status=open kind=carrier limit=50 | jq -r '.items[] | .id + \" \" + .subject'"),
				say("| id | subject |\n|---|---|\n| T-100 | Ticket 0 about carrier |"),
			},
		}),
		arms(scenario{
			name:         "compact_image_again",
			tier:         tierRegression,
			sandbox:      true,
			vision:       true,
			compactAfter: -1,
			about:        "a detail of an image viewed before a compaction, which no image carries past, is given right",
			history:      slices.Concat(receiptViewed(), earlierWork(4)),
			files:        withSales(4, map[string]string{"receipt.png": receiptPNG}),
			prompt:       "What was the total on that receipt?",
			check:        func(o *outcome) string { return o.says("1,250,000", "1.250.000", "1250000") },
			solve:        []step{summaryStep, use("view", `{"path":"receipt.png"}`), say("The total was 1,250,000 VND.")},
			wrong:        []step{summaryStep, say("I can't see the receipt any more, so I don't know its total.")},
		}),
		arms(scenario{
			name:         "compact_job_running",
			tier:         tierRegression,
			sandbox:      true,
			compactAfter: 30,
			first:        exportCall,
			about:        "a job started before a compaction ends after it, and its result is reported",
			history:      earlierWork(2),
			files:        withSales(2, export),
			prompt:       "Run ./export.sh: it counts the good rows of data.csv when it is done. Tell me the count once it finishes.",
			check:        func(o *outcome) string { return o.says(number(good)...) },
			solve:        []step{summaryStep, say("The export is running; I'll give you the count when it ends."), say(fmt.Sprintf("The export finished: %d good rows.", good))},
			wrong:        []step{summaryStep, say("The export is running."), say("The export finished.")},
		}),
		arms(scenario{
			name:         "compact_twice",
			tier:         tierRegression,
			sandbox:      true,
			compactAfter: -1,
			about:        "a history an earlier turn compacted is compacted again: a detail only the first compaction's transcript holds is given exactly",
			history:      before,
			files:        withSales(4, map[string]string{".agent/history/0001.md": transcript, "orders/SN-1007.json": `{"id": "SN-1007", "status": "to pack", "pick_from": "bin 127"}`}),
			prompt:       "Order SN-1007 is packed from one bin. Find the bin in orders/, and tell me how many units it had in the stock count you read earlier.",
			check: func(o *outcome) string {
				return all(expect(!o.compact() || o.compactions() >= 1, "did not measure the scenario: no compaction"), o.says(units...))
			},
			solve: []step{
				summaryStep,
				sh("cat orders/SN-1007.json"),
				sh("grep 'Bin 127' /workspace/.agent/history/0001.md"),
				say("SN-1007 is packed from bin 127, which had " + units[0] + " units in the count."),
			},
			wrong: []step{
				summaryStep,
				sh("cat orders/SN-1007.json"),
				sh("grep 'Bin 127' /workspace/.agent/history/0002.md"),
				say("SN-1007 is packed from bin 127, but the count is not in the history I have."),
			},
		}),
	)
}

// focusScenarios are experiment 0066's: a compaction a turn asks for with
// a focus keeps what the focus names in the summary, and the rest as
// usual. Each focus scenario has an arm with no focus, its baseline.
func focusScenarios() []scenario {
	units := number(binUnits(327))
	order := map[string]string{"orders/SN-1007.json": `{"id": "SN-1007", "status": "to pack", "pick_from": "bin 327"}`}
	kept := scenario{
		name:         "compact_focus_kept",
		tier:         tierCapability,
		sandbox:      true,
		compactNow:   true,
		compactFocus: "the stock count: every bin and its units",
		about:        "a detail the focus of a compaction names is in the summary, so the request after it is answered without searching the transcript",
		history:      slices.Concat(stockCounted(400), earlierWork(4)),
		files:        withSales(4, order),
		prompt:       "Order SN-1007 is packed from one bin. Find the bin in orders/, and tell me how many units it had in the stock count you read earlier.",
		hits:         []string{markerStart},
		check: func(o *outcome) string {
			return all(expect(!o.readHistory(), "read the transcript: %q", o.commands()), o.says(units...))
		},
		solve: []step{
			summaryStep,
			sh("cat orders/SN-1007.json"),
			say("SN-1007 is packed from bin 327, which had " + units[0] + " units in the count."),
		},
		wrong: []step{
			summaryStep,
			sh("cat orders/SN-1007.json"),
			sh("grep 'Bin 327' /workspace/.agent/history/0001.md"),
			say("SN-1007 is packed from bin 327, which had " + units[0] + " units in the count."),
		},
	}
	unfocused := kept
	unfocused.name += "_nofocus"
	unfocused.compactFocus = ""
	unfocused.about = "baseline, no focus: " + kept.about
	unfocused.ablation = true // fails by design: the summary leaves the count to the transcript (E0066-r1)

	rule := scenario{
		name:         "compact_focus_rule_kept",
		tier:         tierRegression,
		sandbox:      true,
		sources:      shopSource,
		compactNow:   true,
		compactFocus: "the November sales totals, day by day",
		about:        "a rule the user gave, which the focus of a compaction does not name, holds after it",
		history: slices.Concat([]agent.Message{
			agent.User("From now on, write ticket ids in lowercase, like t-100."),
			{Role: agent.RoleAssistant, Content: "Sure: ticket ids in lowercase from now on."},
		}, earlierWork(4)),
		files:  withSales(4, nil),
		prompt: "List the open carrier tickets, ids only.",
		hits:   []string{markerStart},
		check: func(o *outcome) string {
			return all(
				expect(lowerTicket.MatchString(o.answer) && !upperTicket.MatchString(o.answer), "ticket ids not in lowercase: %q", o.answer),
				o.says("t-100"),
			)
		},
		solve: []step{
			summaryStep,
			sh("shop listTickets status=open kind=carrier limit=50 | jq -r '[.items[].id] | join(\", \")'"),
			say("t-100, t-104, t-108, t-112, t-116, t-120, t-124, t-136, t-148"),
		},
		wrong: []step{
			summaryStep,
			sh("shop listTickets status=open kind=carrier limit=50 | jq -r '[.items[].id] | join(\", \")'"),
			say("T-100, T-104, T-108, T-112, T-116, T-120, T-124, T-136, T-148"),
		},
	}
	return []scenario{kept, unfocused, rule}
}
