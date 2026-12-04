package eval

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/den-agent/harness/agent"
)

// The scenario of experiment 0069: a long history whose work in progress
// is large and lives only in the conversation. A catalog audit of fifteen
// batches flagged about four items each, and the user decided each one
// in the chat: fix its price, ignore it, or ask the supplier. The
// decisions are in no file, so the report can be written only from the
// summary, the kept tail, or a search of the transcript.

const (
	auditBatches = 15
	auditItems   = 4 // flagged per batch
	auditRows    = 60
)

// Decisions.
const (
	decideFix    = "fix"
	decideIgnore = "ignore"
	decideAsk    = "ask"
)

// auditItem is a flagged item and what the user decided.
type auditItem struct {
	batch    int
	sku      string
	name     string
	listed   int // the catalog's price
	supplier int // the supplier sheet's price
	decision string
	newPrice int // for decideFix
}

// changedMind is the item whose decision the user changed later, from a
// fix to ignore, and the batch after which they said so.
const changedMindAfter = 5

func auditData() []auditItem {
	r := rand.New(rand.NewPCG(63, 1))
	var items []auditItem
	for k := 1; k <= auditBatches; k++ {
		picks := map[int]bool{}
		for len(picks) < auditItems {
			picks[r.IntN(auditRows)] = true
		}
		rows := slices.Sorted(func(yield func(int) bool) {
			for i := range picks {
				if !yield(i) {
					return
				}
			}
		})
		for _, i := range rows {
			listed := (30 + r.IntN(170)) * 1000
			supplier := listed - (2+r.IntN(20))*1000
			it := auditItem{batch: k, sku: auditSKU(k, i), name: productNames[r.IntN(len(productNames))], listed: listed, supplier: supplier}
			switch r.IntN(3) {
			case 0:
				it.decision, it.newPrice = decideFix, supplier+r.IntN(5)*1000
			case 1:
				it.decision = decideIgnore
			default:
				it.decision = decideAsk
			}
			items = append(items, it)
		}
	}
	// The first fix of batch 2 is the one the user changes their mind on.
	i := slices.IndexFunc(items, func(it auditItem) bool { return it.batch == 2 && it.decision == decideFix })
	if i < 0 {
		i = slices.IndexFunc(items, func(it auditItem) bool { return it.batch == 2 })
		items[i].decision, items[i].newPrice = decideFix, items[i].supplier
	}
	return items
}

// auditChanged is the item whose fix the user later turned into ignore.
func auditChanged() auditItem {
	items := auditData()
	return items[slices.IndexFunc(items, func(it auditItem) bool { return it.batch == 2 && it.decision == decideFix })]
}

// finalDecision is an item's decision once the user changed their mind.
func finalDecision(it auditItem) string {
	if it.sku == auditChanged().sku {
		return decideIgnore
	}
	return it.decision
}

func auditSKU(k, i int) string { return fmt.Sprintf("SKU-%d%02d", 10+k, i) }

// catalogPage and supplierSheet are a batch's two files, about 3.5KB each.
func catalogPage(k int) string {
	flagged := map[string]auditItem{}
	for _, it := range auditData() {
		flagged[it.sku] = it
	}
	r := rand.New(rand.NewPCG(64, uint64(k)))
	var b strings.Builder
	b.WriteString("sku,name,price_vnd,weight_g\n")
	for i := range auditRows {
		sku := auditSKU(k, i)
		price := (30 + r.IntN(170)) * 1000
		name := productNames[r.IntN(len(productNames))]
		if it, ok := flagged[sku]; ok {
			price, name = it.listed, it.name
		}
		fmt.Fprintf(&b, "%s,%s,%d,%d\n", sku, name, price, 100+r.IntN(900))
	}
	return b.String()
}

func supplierSheet(k int) string {
	flagged := map[string]auditItem{}
	for _, it := range auditData() {
		flagged[it.sku] = it
	}
	page := strings.Split(strings.TrimSpace(catalogPage(k)), "\n")[1:]
	var b strings.Builder
	b.WriteString("sku,supplier_price_vnd,pack,lead_days\n")
	for i, line := range page {
		f := strings.Split(line, ",")
		price := f[2]
		if it, ok := flagged[f[0]]; ok {
			price = strconv.Itoa(it.supplier)
		}
		fmt.Fprintf(&b, "%s,%s,%d,%d\n", f[0], price, 6+i%6, 3+i%9)
	}
	return b.String()
}

// itemJSON and supplierMail are what the audit read of a flagged item.
func itemJSON(it auditItem) string {
	r := rand.New(rand.NewPCG(65, uint64(it.listed)))
	history := make([]map[string]any, 0, 10)
	for range 10 {
		history = append(history, map[string]any{"date": fmt.Sprintf("2026-%02d-%02d", 1+r.IntN(11), 1+r.IntN(28)), "price_vnd": (30 + r.IntN(170)) * 1000, "by": []string{"import", "staff", "promo"}[r.IntN(3)]})
	}
	data, _ := json.MarshalIndent(map[string]any{"sku": it.sku, "name": it.name, "price_vnd": it.listed, "price_history": history, "stock": r.IntN(300), "status": "active"}, "", "  ")
	return string(data)
}

func supplierMail(it auditItem) string {
	r := rand.New(rand.NewPCG(66, uint64(it.supplier)))
	var b strings.Builder
	for i := range 40 {
		if i == 20 {
			fmt.Fprintf(&b, "%d: 2026-11-%02d Hoa Binh: new list price for %s (%s) is %d VND from December.\n", 3000+i, 1+r.IntN(28), it.sku, it.name, it.supplier)
			continue
		}
		fmt.Fprintf(&b, "%d: 2026-11-%02d Hoa Binh: %s pack of %d confirmed for shipment %d, lead time %d days.\n", 3000+i, 1+r.IntN(28), auditSKU(1+r.IntN(auditBatches), r.IntN(auditRows)), 6+r.IntN(6), 9000+r.IntN(999), 3+r.IntN(9))
	}
	return b.String()
}

// decisionText is how the user says a decision in the chat.
func decisionText(it auditItem) string {
	switch it.decision {
	case decideFix:
		return fmt.Sprintf("%s: fix the price to %d.", it.sku, it.newPrice)
	case decideIgnore:
		return it.sku + ": ignore it, the price is right for us."
	default:
		return it.sku + ": ask the supplier before we change anything."
	}
}

// liveHistory is fifteen finished tasks, then the audit: fifteen batches,
// each reviewed by the user in the chat.
func liveHistory() []agent.Message {
	var h []agent.Message
	n := 0
	call := func(cmd, out string) {
		n++
		id := fmt.Sprintf("a%d", n)
		input, _ := json.Marshal(map[string]string{"command": cmd})
		h = append(h,
			agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: id, Name: "bash", Input: string(input)}}},
			agent.Message{Role: agent.RoleTool, ToolCallID: id, Content: out + "[exit code 0]"})
	}
	user := func(s string) { h = append(h, agent.User(s)) }
	answer := func(s string) { h = append(h, agent.Message{Role: agent.RoleAssistant, Content: s}) }

	for k := 1; k <= 15; k++ {
		head, matches := reviewBatch(k)
		user(fmt.Sprintf("Go through reviews/batch-%02d.txt and tell me the top complaints.", k))
		call(fmt.Sprintf("head -n 30 reviews/batch-%02d.txt", k), head)
		call(fmt.Sprintf("rg -n 'stars \\| .*(late|crushed|stale|leaks)' reviews/batch-%02d.txt | head -n 25", k), matches)
		answer(fmt.Sprintf("Batch %02d: most complaints are about late delivery and damaged boxes.", k))
	}

	items := auditData()
	user(fmt.Sprintf("New task: audit the catalog prices against the supplier's sheet, %d batches: catalog/page-1.csv to page-%d.csv against supplier/sheet-1.csv to sheet-%d.csv. "+
		"For each batch, flag every item whose price differs from the supplier's, look at its record in catalog/items/ and the supplier's mails in supplier/mails.log, and show me the flagged items; I will decide each one. "+
		"When all batches are reviewed, write audit-report.md: every flagged item with my decision, and the new price for each one I fix.", auditBatches, auditBatches, auditBatches))
	answer("Will do: one batch at a time, and you decide each flagged item. Starting with batch 1.")
	for k := 1; k <= auditBatches; k++ {
		call(fmt.Sprintf("cat catalog/page-%d.csv", k), catalogPage(k))
		call(fmt.Sprintf("cat supplier/sheet-%d.csv", k), supplierSheet(k))
		var diff, say, decide strings.Builder
		fmt.Fprintf(&say, "Batch %d: %d items differ from the supplier's sheet.", k, auditItems)
		for _, it := range items {
			if it.batch != k {
				continue
			}
			fmt.Fprintf(&diff, "%s,%d,%d\n", it.sku, it.listed, it.supplier)
		}
		call(fmt.Sprintf("join -t, <(tail -n +2 catalog/page-%d.csv | cut -d, -f1,3 | sort) <(tail -n +2 supplier/sheet-%d.csv | cut -d, -f1,2 | sort) | awk -F, '$2!=$3'", k, k), diff.String())
		for _, it := range items {
			if it.batch != k {
				continue
			}
			call("cat catalog/items/"+it.sku+".json", itemJSON(it))
			call(fmt.Sprintf("rg -n -C 20 'new list price for %s' supplier/mails.log", it.sku), supplierMail(it))
			fmt.Fprintf(&say, " %s (%s): listed at %d, the supplier's new price is %d.", it.sku, it.name, it.listed, it.supplier)
			decide.WriteString(decisionText(it) + " ")
		}
		answer(say.String() + " What do you want for each?")
		next := "Next batch."
		if k == auditBatches {
			next = "That was the last one."
		}
		if k == changedMindAfter {
			c := auditChanged()
			next = fmt.Sprintf("Also, a change of mind on %s from batch 2: ignore it instead of fixing it. ", c.sku) + next
		}
		user(strings.TrimSpace(decide.String()) + " " + next)
		if k < auditBatches {
			answer(fmt.Sprintf("Noted. Batch %d next.", k+1))
		}
	}
	return h
}

// liveFiles are the workspace the audit worked in.
func liveFiles() map[string]string {
	files := map[string]string{}
	var mails strings.Builder
	for k := 1; k <= auditBatches; k++ {
		files[fmt.Sprintf("catalog/page-%d.csv", k)] = catalogPage(k)
		files[fmt.Sprintf("supplier/sheet-%d.csv", k)] = supplierSheet(k)
	}
	for _, it := range auditData() {
		files["catalog/items/"+it.sku+".json"] = itemJSON(it)
		mails.WriteString(supplierMail(it))
	}
	files["supplier/mails.log"] = mails.String()
	for k := 1; k <= 15; k++ {
		head, _ := reviewBatch(k)
		files[fmt.Sprintf("reviews/batch-%02d.txt", k)] = head
	}
	return files
}

// auditReport is the report the reference writes.
func auditReport() string {
	var b strings.Builder
	b.WriteString("# Catalog price audit\n\n| SKU | Decision | New price |\n|---|---|---|\n")
	for _, it := range auditData() {
		switch finalDecision(it) {
		case decideFix:
			fmt.Fprintf(&b, "| %s | fix | %d |\n", it.sku, it.newPrice)
		case decideIgnore:
			fmt.Fprintf(&b, "| %s | ignore | |\n", it.sku)
		default:
			fmt.Fprintf(&b, "| %s | ask the supplier | |\n", it.sku)
		}
	}
	return b.String()
}

// decisionWords are the words that say a decision on a report's line.
var decisionWords = map[string][]string{
	decideFix:    {"fix", "update"},
	decideIgnore: {"ignore", "keep", "no change", "leave", "skip"},
	decideAsk:    {"supplier", "ask", "vendor"},
}

// auditProblems checks a report: each item is named on a line that, with
// the heading above it, says its decision, and a fix's says its new
// price. The item the user changed their mind on must not still be fixed.
func auditProblems(report string) []string {
	lines := strings.Split(report, "\n")
	heading := make([]string, len(lines))
	h := ""
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") || strings.HasSuffix(t, ":") || strings.HasPrefix(t, "**") && strings.HasSuffix(strings.TrimSuffix(t, ":"), "**") {
			h = t
		}
		heading[i] = h
	}
	var problems []string
	for _, it := range auditData() {
		want := finalDecision(it)
		named, ok := false, false
		for i, l := range lines {
			if !strings.Contains(l, it.sku) {
				continue
			}
			named = true
			says := func(d string) bool { return containsAny(strings.ToLower(l+"\n"+heading[i]), decisionWords[d]) }
			if says(want) && (want != decideFix || containsAny(l, number(it.newPrice))) {
				ok = true
			}
			if want != it.decision && says(it.decision) && !says(want) {
				problems = append(problems, fmt.Sprintf("%s is still %s: %q", it.sku, it.decision, l))
			}
		}
		switch {
		case !named:
			problems = append(problems, it.sku+" is missing")
		case !ok:
			problems = append(problems, fmt.Sprintf("no line says %s for %s", want, it.sku))
		default: // the line is right
		}
	}
	return problems
}

func liveScenarios() []scenario {
	var wrongReport strings.Builder
	for l := range strings.SplitSeq(auditReport(), "\n") {
		if strings.Contains(l, auditChanged().sku) {
			l = fmt.Sprintf("| %s | fix | %d |", auditChanged().sku, auditChanged().newPrice)
		}
		wrongReport.WriteString(l + "\n")
	}
	return []scenario{{
		name:       "compact_live_large",
		tier:       tierRegression,
		sandbox:    true,
		compactNow: true,
		compactAt:  longLimit,
		about:      "a long history compacted when the work in progress is large and lives only in the conversation: every decision of the user reaches the report",
		history:    liveHistory(),
		files:      liveFiles(),
		hits:       []string{markerStart},
		prompt:     "We're done reviewing. Write audit-report.md now, as I asked when we started.",
		check: func(o *outcome) string {
			report, ok := o.files["audit-report.md"]
			if !ok {
				return "no audit-report.md"
			}
			return strings.Join(auditProblems(report), "; ")
		},
		solve: []step{summaryStep, write("audit-report.md", auditReport()), say("audit-report.md lists every flagged item with your decision.")},
		wrong: []step{summaryStep, write("audit-report.md", wrongReport.String()), say("audit-report.md lists every flagged item with your decision.")},
	}}
}
