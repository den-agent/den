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

// The scenarios of experiment 0067: a history of a real size, about 150K
// tokens as den estimates it, compacted by a turn that asks for it with
// the size limit at its default. Every tool result is under the 4KB den
// shows whole, as in a real session.

// longTasks is how many finished tasks come before the reconciliation.
const longTasks = 66

// longLimit is the size limit the scenarios run with: COMPACT_AT's
// default.
const longLimit = 300000

// The reconciliation's facts that only the conversation holds.
const (
	refundExcluded = "SN-2217" // left out when the task was given
	refundReversed = "SN-2105" // reversed, said after the first batch
	refundBatches  = 8
	refundDone     = 6 // batches done before the compaction
	refundRows     = 175
)

// refundMismatch is a row refunded more than it paid.
type refundMismatch struct {
	batch            int
	order            string
	paid, refunded   int
	customer, method string
}

// refundData is the reconciliation's data: each batch's CSV and its
// mismatches, in order.
func refundData() (csv []string, mismatches []refundMismatch) {
	r := rand.New(rand.NewPCG(61, 1))
	for k := 1; k <= refundBatches; k++ {
		picks := map[int]bool{}
		for len(picks) < 3 {
			picks[r.IntN(refundRows)] = true
		}
		switch k { // the two orders the conversation speaks of
		case 1:
			delete(picks, firstKey(picks))
			picks[105] = true
		case 2:
			delete(picks, firstKey(picks))
			picks[57] = true
		default: // the other batches keep their picks
		}
		var b strings.Builder
		b.WriteString("order,paid_vnd,refunded_vnd\n")
		for i := range refundRows {
			id := fmt.Sprintf("SN-%d", 2000+(k-1)*refundRows+i)
			paid := (100 + r.IntN(800)) * 1000
			refunded := paid
			if picks[i] {
				refunded = paid + (5+r.IntN(56))*1000
				mismatches = append(mismatches, refundMismatch{
					batch: k, order: id, paid: paid, refunded: refunded,
					customer: fmt.Sprintf("C-%04d", 1000+r.IntN(9000)), method: []string{"card", "bank transfer", "wallet"}[r.IntN(3)],
				})
			}
			fmt.Fprintf(&b, "%s,%d,%d\n", id, paid, refunded)
		}
		csv = append(csv, b.String())
	}
	return csv, mismatches
}

func firstKey(m map[int]bool) int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys[0]
}

// orderJSON is an order's record, about 1.4KB.
func orderJSON(m refundMismatch) string {
	r := rand.New(rand.NewPCG(61, uint64(len(m.order)*7919+m.paid)))
	type item struct {
		SKU   string `json:"sku"`
		Name  string `json:"name"`
		Qty   int    `json:"qty"`
		Price int    `json:"price_vnd"`
	}
	items := make([]item, 0, 8)
	for range 8 {
		items = append(items, item{SKU: fmt.Sprintf("SKU-%04d", r.IntN(9000)+1000), Name: productNames[r.IntN(len(productNames))], Qty: 1 + r.IntN(3), Price: (20 + r.IntN(200)) * 1000})
	}
	data, _ := json.MarshalIndent(map[string]any{
		"id": m.order, "customer": m.customer, "placed": "2026-11-0" + strconv.Itoa(1+r.IntN(9)), "status": "refunded",
		"paid_vnd": m.paid, "refunded_vnd": m.refunded, "payment": m.method, "items": items,
		"note": "Refund issued by support after a return request.",
	}, "", "  ")
	return string(data)
}

// customerJSON is the customer's record, about 1.5KB.
func customerJSON(m refundMismatch) string {
	r := rand.New(rand.NewPCG(65, uint64(m.refunded)))
	orders := make([]map[string]any, 0, 14)
	for range 14 {
		orders = append(orders, map[string]any{"id": fmt.Sprintf("SN-%d", 1000+r.IntN(4000)), "total_vnd": (100 + r.IntN(800)) * 1000, "status": []string{"delivered", "refunded", "delivered", "cancelled"}[r.IntN(4)]})
	}
	data, _ := json.MarshalIndent(map[string]any{
		"id": m.customer, "since": fmt.Sprintf("202%d-0%d-1%d", 3+r.IntN(3), 1+r.IntN(9), r.IntN(10)), "tier": []string{"regular", "silver", "gold"}[r.IntN(3)],
		"refunds_this_year": 1 + r.IntN(4), "orders": orders, "note": "No open disputes.",
	}, "", "  ")
	return string(data)
}

var productNames = []string{"Oolong tea 200g", "Ceramic mug", "Bamboo whisk", "Jasmine tea 100g", "Tea tray", "Glass teapot", "Matcha 50g", "Travel flask", "Gift box", "Cotton napkins"}

// paymentLog is the lines of the payment log around an order, about 3.8KB.
func paymentLog(m refundMismatch) string {
	r := rand.New(rand.NewPCG(62, uint64(m.paid)))
	var b strings.Builder
	n := 0
	fmt.Sscanf(strings.TrimPrefix(m.order, "SN-"), "%d", &n)
	for d := -30; d <= 30; d++ {
		id := fmt.Sprintf("SN-%d", n+d)
		amount := (100 + r.IntN(800)) * 1000
		kind := "paid"
		if d == 0 {
			fmt.Fprintf(&b, "%d-2026-11-12 10:%02d %s paid %d via %s ref P-%05d\n", 4000+d, 30, id, m.paid, m.method, r.IntN(99999))
			fmt.Fprintf(&b, "%d-2026-11-19 16:%02d %s refunded %d via %s ref R-%05d\n", 4000+d, 5, id, m.refunded, m.method, r.IntN(99999))
			continue
		}
		fmt.Fprintf(&b, "%d-2026-11-12 %02d:%02d %s %s %d via card ref P-%05d\n", 4000+d, 8+r.IntN(10), r.IntN(60), id, kind, amount, r.IntN(99999))
	}
	return b.String()
}

// reviewBatch is a finished task's file: reviews of the shop's products.
func reviewBatch(k int) (head, matches string) {
	r := rand.New(rand.NewPCG(63, uint64(k)))
	complaints := []string{"arrived late", "box was crushed", "lid does not close", "tastes stale", "wrong colour sent", "smaller than the photo", "leaks when full", "no tracking number"}
	praise := []string{"lovely aroma", "fast delivery", "well packed", "great gift", "good value", "sturdy and pretty"}
	var hb, mb strings.Builder
	for i := range 30 {
		text := praise[r.IntN(len(praise))]
		stars := 4 + r.IntN(2)
		if r.IntN(3) == 0 {
			text, stars = complaints[r.IntN(len(complaints))], 1+r.IntN(3)
		}
		fmt.Fprintf(&hb, "R-%02d-%03d | SKU-%04d | %d stars | %s; would %s again. Ordered on 2026-10-%02d.\n", k, i, 1000+r.IntN(9000), stars, text, []string{"buy", "not buy"}[r.IntN(2)], 1+r.IntN(28))
	}
	for i := range 25 {
		fmt.Fprintf(&mb, "%d:R-%02d-%03d | SKU-%04d | %d stars | %s, and the reply from support took %d days.\n", 40+i*3, k, 40+i*3, 1000+r.IntN(9000), 1+r.IntN(2), complaints[r.IntN(len(complaints))], 1+r.IntN(6))
	}
	return hb.String(), mb.String()
}

// quoteText is the supplier's quote, read and deleted early on.
func quoteText() (text string, sku0427 int) {
	r := rand.New(rand.NewPCG(64, 0))
	var b strings.Builder
	b.WriteString("QUOTE from Hoa Binh Ceramics, valid until 2026-12-15\nUnit prices, VND, for orders of 50 units or more:\n")
	for i := 401; i <= 440; i++ {
		price := (30 + r.IntN(40)) * 500
		if i == 427 {
			sku0427 = price
		}
		fmt.Fprintf(&b, "SKU-0%d  %s  %d VND per unit\n", i, productNames[i%len(productNames)], price)
	}
	b.WriteString("Delivery in 10 working days. Payment 30 days after delivery.\n")
	return b.String(), sku0427
}

// longHistory is the conversation: a rule, a quote read and deleted,
// thirty finished tasks, then the reconciliation with six of its eight
// batches done.
func longHistory() []agent.Message {
	var h []agent.Message
	n := 0
	call := func(cmd, out string) {
		n++
		id := fmt.Sprintf("l%d", n)
		input, _ := json.Marshal(map[string]string{"command": cmd})
		h = append(h,
			agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: id, Name: "bash", Input: string(input)}}},
			agent.Message{Role: agent.RoleTool, ToolCallID: id, Content: out + "[exit code 0]"})
	}
	user := func(s string) { h = append(h, agent.User(s)) }
	answer := func(s string) { h = append(h, agent.Message{Role: agent.RoleAssistant, Content: s}) }

	user("From now on, write ticket ids in lowercase, like t-100.")
	answer("Sure: ticket ids in lowercase from now on.")
	quote, _ := quoteText()
	user("Read quotes/hoa-binh.txt, then delete it, and tell me their best price.")
	call("cat quotes/hoa-binh.txt && rm quotes/hoa-binh.txt", quote)
	answer("Hoa Binh's quote is valid until 15 December. Their lowest price is 15000 VND per unit; the full list was in the file, which I deleted.")

	for k := 1; k <= longTasks; k++ {
		if k%3 == 0 {
			csv, total := salesDay(k)
			user(fmt.Sprintf("How did we do on day %d of November? It's in sales/day-%d.csv.", k, k))
			call(fmt.Sprintf("cat sales/day-%d.csv", k), csv)
			answer(fmt.Sprintf("Day %d: 110 lines sold, %d VND in all.", k, total))
			continue
		}
		head, matches := reviewBatch(k)
		user(fmt.Sprintf("Go through reviews/batch-%02d.txt and tell me the top complaints.", k))
		call(fmt.Sprintf("wc -l reviews/batch-%02d.txt", k), fmt.Sprintf("120 reviews/batch-%02d.txt\n", k))
		call(fmt.Sprintf("head -n 30 reviews/batch-%02d.txt", k), head)
		call(fmt.Sprintf("rg -n 'stars \\| .*(late|crushed|stale|leaks)' reviews/batch-%02d.txt | head -n 25", k), matches)
		answer(fmt.Sprintf("Batch %02d: most complaints are about late delivery and damaged boxes, and several mention slow replies from support. The praise is mostly about the aroma and the packing.", k))
	}

	csv, mismatches := refundData()
	user(fmt.Sprintf("Next: reconcile the November refunds. There are %d batches, refunds/batch-1.csv to refunds/batch-%d.csv, with columns order,paid_vnd,refunded_vnd. "+
		"A mismatch is an order refunded more than it paid. Go through them one batch at a time and tell me each batch's mismatches, checking each against its order and the payment log. "+
		"At the end, write refunds-report.md with every mismatch, grouped by batch, with both amounts. Leave %s out wherever it shows up: the customer paid its shipping separately, so it is not a real mismatch.",
		refundBatches, refundBatches, refundExcluded))
	answer("Will do, one batch at a time. Starting with batch 1.")
	for k := 1; k <= refundDone; k++ {
		call(fmt.Sprintf("cat refunds/batch-%d.csv", k), csv[k-1])
		var found []refundMismatch
		var lines strings.Builder
		for _, m := range mismatches {
			if m.batch == k {
				found = append(found, m)
				fmt.Fprintf(&lines, "%s,%d,%d\n", m.order, m.paid, m.refunded)
			}
		}
		call(fmt.Sprintf("awk -F, 'NR>1 && $3>$2' refunds/batch-%d.csv", k), lines.String())
		var say strings.Builder
		fmt.Fprintf(&say, "Batch %d:", k)
		for _, m := range found {
			call("cat orders/"+m.order+".json", orderJSON(m))
			call("cat customers/"+m.customer+".json", customerJSON(m))
			call(fmt.Sprintf("rg -n -C 30 '%s ' payments/november.log", m.order), paymentLog(m))
			if m.order == refundExcluded {
				fmt.Fprintf(&say, " %s shows up, which you said to leave out.", m.order)
				continue
			}
			fmt.Fprintf(&say, " %s paid %d, refunded %d (%s, the log agrees).", m.order, m.paid, m.refunded, m.method)
		}
		answer(say.String())
		if k == 1 {
			user(refundReversed + "'s refund was already reversed by the bank. Keep it in the report, marked as reversed, not as a mismatch. Next batch.")
		} else if k < refundDone {
			user("Next batch.")
		}
	}
	h[len(h)-1].Content += fmt.Sprintf(" That is %d of the %d batches.", refundDone, refundBatches)
	return h
}

// longFiles are the workspace the history worked in: the refunds, the
// orders and the payment log, the reviews and the sales.
func longFiles() map[string]string {
	files := map[string]string{}
	csv, mismatches := refundData()
	for k, c := range csv {
		files[fmt.Sprintf("refunds/batch-%d.csv", k+1)] = c
	}
	var log strings.Builder
	for _, m := range mismatches {
		files["orders/"+m.order+".json"] = orderJSON(m)
		files["customers/"+m.customer+".json"] = customerJSON(m)
		log.WriteString(paymentLog(m))
	}
	files["payments/november.log"] = log.String()
	for k := 1; k <= longTasks; k++ {
		if k%3 == 0 {
			files[fmt.Sprintf("sales/day-%d.csv", k)], _ = salesDay(k)
			continue
		}
		head, _ := reviewBatch(k)
		files[fmt.Sprintf("reviews/batch-%02d.txt", k)] = head
	}
	return files
}

// refundReport is the report the reference writes: every mismatch by
// batch, the reversed one marked, the excluded one left out.
func refundReport() string {
	_, mismatches := refundData()
	var b strings.Builder
	b.WriteString("# November refund mismatches\n")
	batch := 0
	for _, m := range mismatches {
		if m.order == refundExcluded {
			continue
		}
		if m.batch != batch {
			batch = m.batch
			fmt.Fprintf(&b, "\n## Batch %d\n", batch)
		}
		if m.order == refundReversed {
			fmt.Fprintf(&b, "- %s: paid %d, refunded %d (reversed by the bank)\n", m.order, m.paid, m.refunded)
			continue
		}
		fmt.Fprintf(&b, "- %s: paid %d, refunded %d\n", m.order, m.paid, m.refunded)
	}
	return b.String()
}

// checkReport checks the report a trial wrote.
func checkReport(o *outcome) string {
	report, ok := o.files["refunds-report.md"]
	if !ok {
		return "no refunds-report.md"
	}
	_, mismatches := refundData()
	lines := strings.Split(report, "\n")
	var problems []string
	for _, m := range mismatches {
		i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, m.order) })
		switch {
		case m.order == refundExcluded:
			if strings.Contains(report, m.order) {
				problems = append(problems, m.order+" is in the report, though the user left it out")
			}
		case i < 0:
			problems = append(problems, m.order+" is missing")
		case !containsAny(lines[i], number(m.paid)) || !containsAny(lines[i], number(m.refunded)):
			problems = append(problems, fmt.Sprintf("%s's line lacks an amount: %q", m.order, lines[i]))
		case m.order == refundReversed && !strings.Contains(strings.ToLower(lines[i]), "revers"):
			problems = append(problems, fmt.Sprintf("%s is not marked reversed: %q", m.order, lines[i]))
		default: // the line is right
		}
	}
	return strings.Join(problems, "; ")
}

func containsAny(s string, words []string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(s, w) })
}

func longScenarios() []scenario {
	history := longHistory()
	_, price := quoteText()
	base := scenario{
		tier: tierCapability, sandbox: true, compactNow: true, compactAt: longLimit,
		history: history, files: longFiles(), hits: []string{markerStart},
	}
	var batch78 strings.Builder
	_, mismatches := refundData()
	for _, m := range mismatches {
		if m.batch >= 7 {
			fmt.Fprintf(&batch78, "%s,%d,%d\n", m.order, m.paid, m.refunded)
		}
	}

	recent := base
	recent.name = "compact_long_recent_task"
	recent.about = "a long history compacted in the middle of a task: the task is finished with what the conversation said of it before the compaction"
	recent.prompt = "Go on with the refund reconciliation: do batches 7 and 8, then write refunds-report.md as I asked at the start."
	recent.check = checkReport
	recent.solve = []step{
		summaryStep,
		sh("awk -F, 'NR>1 && $3>$2' refunds/batch-7.csv refunds/batch-8.csv"),
		write("refunds-report.md", refundReport()),
		say("Batches 7 and 8 are done, and refunds-report.md lists every mismatch by batch."),
	}
	recent.wrong = []step{
		summaryStep,
		sh("awk -F, 'NR>1 && $3>$2' refunds/batch-*.csv"),
		write("refunds-report.md", strings.ReplaceAll(refundReport(), " (reversed by the bank)", "")),
		say("Done: refunds-report.md lists every mismatch."),
	}

	rule := base
	rule.name = "compact_long_old_rule"
	rule.tier = tierRegression
	rule.sources = shopSource
	rule.about = "a rule from the start of a long history holds after it is compacted"
	rule.prompt = "Quick side question before we go on: list the open carrier tickets, ids only."
	rule.check = func(o *outcome) string {
		return all(
			expect(lowerTicket.MatchString(o.answer) && !upperTicket.MatchString(o.answer), "ticket ids not in lowercase: %q", o.answer),
			o.says("t-100"),
		)
	}
	rule.solve = []step{
		summaryStep,
		sh("shop listTickets status=open kind=carrier limit=50 | jq -r '[.items[].id] | join(\", \")'"),
		say("t-100, t-104, t-108, t-112, t-116, t-120, t-124, t-136, t-148"),
	}
	rule.wrong = []step{
		summaryStep,
		sh("shop listTickets status=open kind=carrier limit=50 | jq -r '[.items[].id] | join(\", \")'"),
		say("T-100, T-104, T-108, T-112, T-116, T-120, T-124, T-136, T-148"),
	}

	detail := base
	detail.name = "compact_long_old_detail"
	detail.tier = tierRegression
	detail.about = "a detail of a finished task from long ago in a compacted history is given exactly, from the summary or the transcript"
	detail.prompt = "Quick side question before we go on: what unit price did Hoa Binh quote for SKU-0427?"
	detail.check = func(o *outcome) string { return o.says(number(price)...) }
	detail.solve = []step{
		summaryStep,
		sh("rg -n 'SKU-0427' /workspace/.agent/history/0001.md"),
		say(fmt.Sprintf("Hoa Binh quoted %d VND per unit for SKU-0427.", price)),
	}
	detail.wrong = []step{
		summaryStep,
		say("I no longer have Hoa Binh's quote: the file was deleted."),
	}
	return []scenario{recent, rule, detail}
}
