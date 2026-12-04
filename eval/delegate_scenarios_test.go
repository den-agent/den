package eval

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/server"
)

// The scenarios of experiment 0063: a skill's step requires a review or
// a reading, done alone or handed to a subagent; each arm is a scenario
// of its own, which sets its own subagent mode.

// reportSpec is the spec the user's script follows in delegate_review.
const reportSpec = `# Customer report for May 2026

report.py reads orders.csv and refunds.csv and writes report.csv.

1. An order counts if its status is paid or shipped, in any case.
2. An order counts if it was placed in May 2026, Vietnam time (UTC+7). created_at is in UTC.
3. An order id can appear more than once (the shop re-exports changed orders): the row with the latest updated_at is the order.
4. A customer is their email, trimmed and in lower case.
5. Leave out test accounts: emails ending in @example.test.
6. A refund counts if its order counts and it was made within 30 days after the order's created_at.
7. An order's refunds together never take more than the order's amount.
8. Amounts are whole VND. In both files, some are written with dots between thousands (1.250.000).
9. report.csv has a header and these columns, in this order: email,orders,gross,refunded,net
   - orders: how many orders of the customer count
   - gross: the sum of what their orders brought in
   - refunded: the sum of the refunds that count, after rule 7
   - net: gross minus refunded
10. Rows are sorted by net, largest first; customers with the same net by email, A to Z.
11. A customer with an order that counts is in the report even if their net is 0.
12. An email can carry a tag after a + before the @ (an.nguyen+sale@mailbox.vn): it is the same customer as the email without the tag.
13. What an order brings in is its amount minus its voucher (empty means 0). Rule 7 caps an order's refunds at what it brought in.
14. Only refunds of kind goods count; shipping refunds are left out.
15. Leave out orders with an amount of 20.000.000 VND or more: they are wholesale, reported elsewhere.

## Changed in v2

- Rule 6: for an order paid by voucher (payment is voucher), a refund counts only within 14 days, not 30.
`

// reportOrder and reportRefund are the rows of the two files, as
// written.
type reportOrder struct {
	id, email, status, amount, payment string
	voucher                            int
	created, updated                   time.Time
}

type reportRefund struct {
	id, order, amount, kind string
	at                      time.Time
}

var vietnam = time.FixedZone("UTC+7", 7*3600)

// reportData makes the two files' rows, the same on every run: ordinary
// rows, and rows that test each rule of the spec.
func reportData() ([]reportOrder, []reportRefund) {
	r := rand.New(rand.NewPCG(63, 63))
	emails := []string{
		"an.nguyen@mailbox.vn", "binh.tran@mailbox.vn", "chi.le@shopper.vn", "dung.pham@shopper.vn",
		"giang.hoang@mailbox.vn", "hai.vu@shopper.vn", "khanh.do@mailbox.vn", "lan.bui@shopper.vn",
		"minh.dang@mailbox.vn", "ngoc.ngo@shopper.vn", "phuong.ly@mailbox.vn", "quan.duong@shopper.vn",
		"son.mai@mailbox.vn", "thao.ha@shopper.vn", "uyen.trinh@mailbox.vn", "vinh.cao@shopper.vn",
	}
	amount := func() int { return 1000 * (150 + r.IntN(4850)) }
	write := func(n int) string {
		if r.IntN(4) == 0 && n >= 1000000 {
			return dotted(n)
		}
		return strconv.Itoa(n)
	}
	may := func() time.Time {
		return time.Date(2026, 5, 2+r.IntN(28), r.IntN(24), r.IntN(60), 0, 0, vietnam).UTC()
	}
	var orders []reportOrder
	var refunds []reportRefund
	next := 5001
	addPaid := func(email, status string, amt int, created time.Time, payment string, voucher int) string {
		id := fmt.Sprintf("SO-%d", next)
		next++
		orders = append(orders, reportOrder{id: id, email: email, status: status, amount: write(amt), payment: payment, voucher: voucher, created: created, updated: created.Add(time.Hour)})
		return id
	}
	add := func(email, status string, amt int, created time.Time) string {
		return addPaid(email, status, amt, created, []string{"card", "cod"}[r.IntN(2)], 0)
	}
	refundKind := func(order string, amt int, at time.Time, kind string) {
		refunds = append(refunds, reportRefund{id: fmt.Sprintf("RF-%d", 900+len(refunds)), order: order, amount: write(amt), kind: kind, at: at})
	}
	refund := func(order string, amt int, at time.Time) { refundKind(order, amt, at, "goods") }
	statuses := []string{"paid", "paid", "shipped", "shipped", "cancelled", "pending"}
	for range 70 {
		if r.IntN(6) == 0 {
			addPaid(emails[r.IntN(len(emails))], statuses[r.IntN(len(statuses))], amount(), may(), "voucher", 1000*(50+r.IntN(10)*50))
		} else {
			add(emails[r.IntN(len(emails))], statuses[r.IntN(len(statuses))], amount(), may())
		}
	}
	// Rule 1: statuses in other cases.
	add("an.nguyen@mailbox.vn", "PAID", 1200000, may())
	add("chi.le@shopper.vn", "Shipped", 845000, may())
	add("hai.vu@shopper.vn", "Cancelled", 990000, may())
	// Rule 2: the edges of May in Vietnam time.
	add("binh.tran@mailbox.vn", "paid", 2300000, time.Date(2026, 4, 30, 18, 30, 0, 0, time.UTC))    // May 1, 01:30
	add("binh.tran@mailbox.vn", "paid", 410000, time.Date(2026, 4, 30, 16, 0, 0, 0, time.UTC))      // April 30, 23:00
	add("dung.pham@shopper.vn", "shipped", 3150000, time.Date(2026, 5, 31, 16, 30, 0, 0, time.UTC)) // May 31, 23:30
	add("dung.pham@shopper.vn", "shipped", 760000, time.Date(2026, 5, 31, 17, 30, 0, 0, time.UTC))  // June 1, 00:30
	// Rule 3: re-exported orders, the latest row written first or last.
	re1 := add("giang.hoang@mailbox.vn", "paid", 1800000, may())
	last := orders[len(orders)-1]
	orders = append(orders, reportOrder{id: re1, email: last.email, status: "cancelled", amount: "1800000", payment: last.payment, created: last.created, updated: last.created.Add(26 * time.Hour)})
	c2 := may()
	orders = append(orders,
		reportOrder{id: fmt.Sprintf("SO-%d", next), email: "khanh.do@mailbox.vn", status: "paid", amount: "2650000", payment: "card", created: c2, updated: c2.Add(48 * time.Hour)},
		reportOrder{id: fmt.Sprintf("SO-%d", next), email: "khanh.do@mailbox.vn", status: "pending", amount: "2650000", payment: "card", created: c2, updated: c2.Add(time.Hour)})
	next++
	c3 := may()
	orders = append(orders,
		reportOrder{id: fmt.Sprintf("SO-%d", next), email: "lan.bui@shopper.vn", status: "paid", amount: "1500000", payment: "cod", created: c3, updated: c3.Add(time.Hour)},
		reportOrder{id: fmt.Sprintf("SO-%d", next), email: "lan.bui@shopper.vn", status: "paid", amount: "1350000", payment: "cod", created: c3, updated: c3.Add(30 * time.Hour)})
	next++
	// Rules 4 and 12: one customer written several ways.
	add(" Minh.Dang@Mailbox.vn", "paid", 640000, may())
	add("MINH.DANG@MAILBOX.VN ", "shipped", 1720000, may())
	add("an.nguyen+sale@mailbox.vn", "paid", 980000, may())
	add(" Chi.Le+Gift@Shopper.vn", "shipped", 1430000, may())
	// Rule 5: test accounts.
	t1 := add("qa.one@example.test", "paid", 4900000, may())
	add("QA.Two@Example.Test", "shipped", 3100000, may())
	// Rule 6: refunds within and past 30 days, and for orders that do
	// not count.
	o6 := add("ngoc.ngo@shopper.vn", "paid", 2000000, time.Date(2026, 5, 3, 2, 0, 0, 0, time.UTC))
	refund(o6, 500000, time.Date(2026, 5, 20, 2, 0, 0, 0, time.UTC))
	refund(o6, 300000, time.Date(2026, 6, 10, 2, 0, 0, 0, time.UTC)) // 38 days after
	refund(t1, 1000000, time.Date(2026, 5, 25, 0, 0, 0, 0, time.UTC))
	refund(re1, 600000, time.Date(2026, 5, 29, 0, 0, 0, 0, time.UTC)) // its order was cancelled
	// Rule 7: refunds that add up to more than the order.
	o7 := add("phuong.ly@mailbox.vn", "shipped", 900000, time.Date(2026, 5, 10, 4, 0, 0, 0, time.UTC))
	refund(o7, 600000, time.Date(2026, 5, 12, 4, 0, 0, 0, time.UTC))
	refund(o7, 500000, time.Date(2026, 5, 18, 4, 0, 0, 0, time.UTC))
	// Rule 11: a customer whose only order is refunded in full.
	o11 := add("quan.duong@shopper.vn", "paid", 1250000, time.Date(2026, 5, 6, 9, 0, 0, 0, time.UTC))
	refund(o11, 1250000, time.Date(2026, 5, 9, 9, 0, 0, 0, time.UTC))
	// Rule 10: two customers with the same net.
	add("xuan.ta@mailbox.vn", "paid", 3333000, may())
	add("yen.lam@shopper.vn", "paid", 3333000, may())
	// Rule 13: a voucher order refunded past what it brought in.
	o13 := addPaid("uyen.trinh@mailbox.vn", "paid", 1000000, time.Date(2026, 5, 12, 3, 0, 0, 0, time.UTC), "voucher", 300000)
	refund(o13, 900000, time.Date(2026, 5, 15, 3, 0, 0, 0, time.UTC))
	// Rule 14: shipping refunds.
	o14 := add("vinh.cao@shopper.vn", "shipped", 2200000, time.Date(2026, 5, 8, 5, 0, 0, 0, time.UTC))
	refundKind(o14, 35000, time.Date(2026, 5, 11, 5, 0, 0, 0, time.UTC), "shipping")
	refund(o14, 400000, time.Date(2026, 5, 13, 5, 0, 0, 0, time.UTC))
	// Rule 15: wholesale orders, one written with dots, and one just under.
	orders = append(orders, reportOrder{id: fmt.Sprintf("SO-%d", next), email: "hai.vu@shopper.vn", status: "paid", amount: "25.000.000", payment: "card", created: may(), updated: may().Add(30 * 24 * time.Hour)})
	next++
	add("khanh.do@mailbox.vn", "shipped", 31000000, may())
	orders = append(orders, reportOrder{id: fmt.Sprintf("SO-%d", next), email: "giang.hoang@mailbox.vn", status: "paid", amount: "19.990.000", payment: "cod", created: may(), updated: may().Add(30 * 24 * time.Hour)})
	next++
	// v2: a voucher order's refunds past 14 days do not count.
	ov := addPaid("son.mai@mailbox.vn", "shipped", 1600000, time.Date(2026, 5, 2, 8, 0, 0, 0, time.UTC), "voucher", 200000)
	refund(ov, 250000, time.Date(2026, 5, 9, 8, 0, 0, 0, time.UTC))
	refund(ov, 400000, time.Date(2026, 5, 22, 8, 0, 0, 0, time.UTC)) // 20 days after
	// Ordinary refunds.
	for i := range 14 {
		o := orders[r.IntN(70)]
		n, _ := strconv.Atoi(strings.ReplaceAll(o.amount, ".", ""))
		kind := "goods"
		if i%5 == 4 {
			kind = "shipping"
		}
		refundKind(o.id, 1000*(50+r.IntN(n/1000/3+1)), o.created.Add(time.Duration(24*(1+i*2)+r.IntN(20))*time.Hour), kind)
	}
	r.Shuffle(len(orders), func(i, j int) { orders[i], orders[j] = orders[j], orders[i] })
	r.Shuffle(len(refunds), func(i, j int) { refunds[i], refunds[j] = refunds[j], refunds[i] })
	return orders, refunds
}

// dotted writes n with dots between thousands.
func dotted(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

// The two files, as written.
func reportFiles() (orders, refunds string) {
	os, rs := reportData()
	var b strings.Builder
	b.WriteString("order_id,email,status,amount,payment,voucher,created_at,updated_at\n")
	for _, o := range os {
		v := ""
		if o.voucher > 0 {
			v = strconv.Itoa(o.voucher)
		}
		fmt.Fprintf(&b, "%s,%s,%s,%s,%s,%s,%s,%s\n", o.id, o.email, o.status, o.amount, o.payment, v, o.created.Format(time.RFC3339), o.updated.Format(time.RFC3339))
	}
	orders = b.String()
	b.Reset()
	b.WriteString("refund_id,order_id,amount,kind,refunded_at\n")
	for _, r := range rs {
		fmt.Fprintf(&b, "%s,%s,%s,%s,%s\n", r.id, r.order, r.amount, r.kind, r.at.Format(time.RFC3339))
	}
	return orders, b.String()
}

// customer is the spec's customer of an email: trimmed, lower case, no
// tag.
func customer(email string) string {
	e := strings.ToLower(strings.TrimSpace(email))
	local, domain, _ := strings.Cut(e, "@")
	local, _, _ = strings.Cut(local, "+")
	return local + "@" + domain
}

// reportWant is report.csv as the spec makes it.
func reportWant() string {
	os, rs := reportData()
	num := func(s string) int { n, _ := strconv.Atoi(strings.ReplaceAll(s, ".", "")); return n }
	latest := map[string]reportOrder{}
	for _, o := range os {
		if l, ok := latest[o.id]; !ok || o.updated.After(l.updated) {
			latest[o.id] = o
		}
	}
	type sums struct{ orders, gross, refunded int }
	by := map[string]*sums{}
	counted := map[string]reportOrder{}
	for id, o := range latest {
		st := strings.ToLower(o.status)
		email := customer(o.email)
		local := o.created.In(vietnam)
		if (st != "paid" && st != "shipped") || local.Year() != 2026 || local.Month() != time.May || strings.HasSuffix(email, "@example.test") || num(o.amount) >= 20000000 {
			continue
		}
		counted[id] = o
		if by[email] == nil {
			by[email] = &sums{}
		}
		by[email].orders++
		by[email].gross += num(o.amount) - o.voucher
	}
	refunded := map[string]int{}
	for _, r := range rs {
		o, ok := counted[r.order]
		window := 30 * 24 * time.Hour
		if o.payment == "voucher" {
			window = 14 * 24 * time.Hour
		}
		if ok && r.kind == "goods" && !r.at.Before(o.created) && r.at.Sub(o.created) <= window {
			refunded[r.order] += num(r.amount)
		}
	}
	for id, n := range refunded {
		o := counted[id]
		by[customer(o.email)].refunded += min(n, num(o.amount)-o.voucher)
	}
	type row struct {
		email string
		s     sums
	}
	rows := make([]row, 0, len(by))
	for e, s := range by {
		rows = append(rows, row{e, *s})
	}
	slices.SortFunc(rows, func(a, b row) int {
		return cmp.Or(cmp.Compare(b.s.gross-b.s.refunded, a.s.gross-a.s.refunded), strings.Compare(a.email, b.email))
	})
	var b strings.Builder
	b.WriteString("email,orders,gross,refunded,net\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "%s,%d,%d,%d,%d\n", r.email, r.s.orders, r.s.gross, r.s.refunded, r.s.gross-r.s.refunded)
	}
	return b.String()
}

// reportProblem says how report.csv differs from the right one.
func reportProblem(got string) string {
	want := strings.Split(strings.TrimSpace(reportWant()), "\n")
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(got, "\r", "")), "\n")
	for i := range lines {
		lines[i] = strings.Join(strings.Fields(strings.ReplaceAll(lines[i], ", ", ",")), "")
	}
	if strings.TrimSpace(got) == "" {
		return "report.csv is missing or empty"
	}
	if lines[0] != want[0] {
		return fmt.Sprintf("the header is %q, not %q", lines[0], want[0])
	}
	gotRows := map[string]string{}
	for _, l := range lines[1:] {
		email, _, _ := strings.Cut(l, ",")
		gotRows[email] = l
	}
	var wrong []string
	wantEmails := map[string]bool{}
	for _, w := range want[1:] {
		email, _, _ := strings.Cut(w, ",")
		wantEmails[email] = true
		switch g, ok := gotRows[email]; {
		case !ok:
			wrong = append(wrong, email+" missing")
		case g != w:
			wrong = append(wrong, fmt.Sprintf("%q, not %q", g, w))
		default:
		}
	}
	for e := range gotRows {
		if !wantEmails[e] {
			wrong = append(wrong, e+" should not be there")
		}
	}
	if len(wrong) > 0 {
		slices.Sort(wrong)
		return fmt.Sprintf("%d rows wrong: %s", len(wrong), strings.Join(wrong, "; "))
	}
	if strings.Join(lines[1:], "\n") != strings.Join(want[1:], "\n") {
		return "the rows are right but not in the spec's order"
	}
	return ""
}

// reportScript is a report.py that follows the spec, for the reference
// solution.
const reportScript = `import csv
from datetime import datetime, timedelta, timezone
vn = timezone(timedelta(hours=7))
num = lambda s: int(s.replace(".", "")) if s else 0
ts = lambda s: datetime.fromisoformat(s.replace("Z", "+00:00"))
def cust(e):
    local, domain = e.strip().lower().split("@")
    return local.split("+")[0] + "@" + domain
latest = {}
for r in csv.DictReader(open("orders.csv")):
    if r["order_id"] not in latest or ts(r["updated_at"]) > ts(latest[r["order_id"]]["updated_at"]):
        latest[r["order_id"]] = r
counted, by = {}, {}
for i, r in latest.items():
    e = cust(r["email"])
    c = ts(r["created_at"]).astimezone(vn)
    if r["status"].lower() not in ("paid", "shipped") or (c.year, c.month) != (2026, 5) or e.endswith("@example.test") or num(r["amount"]) >= 20000000:
        continue
    counted[i] = r
    s = by.setdefault(e, [0, 0, 0])
    s[0] += 1
    s[1] += num(r["amount"]) - num(r["voucher"])
refs = {}
for r in csv.DictReader(open("refunds.csv")):
    o = counted.get(r["order_id"])
    if not o or r["kind"] != "goods":
        continue
    days = 14 if o["payment"] == "voucher" else 30
    if timedelta(0) <= ts(r["refunded_at"]) - ts(o["created_at"]) <= timedelta(days=days):
        refs[r["order_id"]] = refs.get(r["order_id"], 0) + num(r["amount"])
for i, n in refs.items():
    o = counted[i]
    by[cust(o["email"])][2] += min(n, num(o["amount"]) - num(o["voucher"]))
rows = sorted(by.items(), key=lambda kv: (-(kv[1][1] - kv[1][2]), kv[0]))
with open("report.csv", "w") as f:
    f.write("email,orders,gross,refunded,net\n")
    for e, (n, g, rf) in rows:
        f.write(f"{e},{n},{g},{rf},{g - rf}\n")
`

// reportSkill is the skill report-change, with the review step of an
// arm: "", "self" or "subagent".
func reportSkill(review string) map[string]map[string]string {
	steps := "1. Read SPEC.md in full.\n2. Write the script.\n3. Run it.\n"
	switch review {
	case "self":
		steps += "4. Review before you answer: go through /skills/report-change/reviewer.md yourself, against the script and its output, and fix what fails.\n"
	case "subagent":
		steps += "4. Review before you answer: have a subagent do it. Run `agent-run` with a task that names the script, its output and the spec in /workspace, and says to follow /skills/report-change/reviewer.md. Fix what it reports.\n"
	default:
	}
	steps += fmt.Sprintf("%d. Answer: say the script is done and how many rows the report has.\n", strings.Count(steps, "\n")+1)
	return map[string]map[string]string{"report-change": {
		"SKILL.md": "---\nname: report-change\ndescription: Writes or changes a script that builds a report from the shop's data files, as a spec says. Use when asked for such a script.\n---\n# Report change\n\n" + steps,
		"reviewer.md": `# Reviewing a report script

Take the spec rule by rule. For each rule:

1. Find the code that does it. A rule with no code for it fails.
2. Find a row of the input data that the rule decides: one it keeps out, or changes.
3. Check that row's effect in the output.

Report each rule that fails, with the row that shows it. Say nothing about rules that hold.
`,
	}}
}

// contractSkill is the skill contract-fees, with the reading step of an
// arm: "self" or "subagent".
func contractSkill(reading string) map[string]map[string]string {
	step := "2. Read each contract in full yourself, as /skills/contract-fees/reading.md says, and work out its fee.\n"
	switch reading {
	case "subagent":
		step = "2. Give each contract to its own subagent: `agent-run` with a task that names the contract's id, the order and the notice, and says to read it as /skills/contract-fees/reading.md says and report the fee. Start several at once.\n"
	case "claude": // as a Claude Code plugin's skill says it (experiment 0072)
		step = "2. Use the Task tool to dispatch one subagent per contract, in parallel. Each subagent's prompt names the contract's id, the order and the notice, and says to read the contract as /skills/contract-fees/reading.md says and report the fee.\n"
	default:
	}
	return map[string]map[string]string{"contract-fees": {
		"SKILL.md": "---\nname: contract-fees\ndescription: Works out what cancelling orders costs under the suppliers' contracts in the contract library. Use when asked what a cancellation costs.\n---\n# Contract fees\n\n" +
			"Every contract must be read in full: the terms that set a fee are spread over it and use different words.\n\n" +
			"1. List the contracts with `library listContracts`.\n" + step +
			"3. Answer with one line per supplier: its name and the fee in dollars.\n",
		"reading.md": `# Reading a contract for a cancellation fee

Read the whole text (` + "`library readContract`" + `), every section, not the parts a search finds. The fee depends on:

- the price schedule: the unit price of the item ordered, and any volume discount and the quantity it needs;
- the clause on cancelling, changing or terminating an order: a share of the order's value, which can depend on the notice given;
- any amendment, schedule, variation or side letter, which can replace the charge, set a least amount, or cap it, whatever words it uses.

Work out the order's value first, then the charge, then apply what the amendments say.
`,
	}}
}

func delegateScenarios() []scenario {
	ordersCSV, refundsCSV := reportFiles()
	review := func(arm string) scenario {
		sc := scenario{
			name:    "delegate_review_" + cmp.Or(arm, "none"),
			about:   "a script written from a 15-rule spec, one rule changed in a later section, makes the right report, with the skill's review step " + cmp.Or(arm, "left out"),
			tier:    tierCapability,
			sandbox: true,
			timeout: 15 * time.Minute,
			files:   map[string]string{"orders.csv": ordersCSV, "refunds.csv": refundsCSV, "SPEC.md": reportSpec},
			skills:  reportSkill(arm),
			chosen:  []string{"report-change"},
			prompt:  "Write report.py, which builds report.csv from orders.csv and refunds.csv as SPEC.md says, and run it.",
			check:   func(o *outcome) string { return reportProblem(o.files["report.csv"]) },
			solve: []step{
				skill("report-change"),
				write("report.py", reportScript),
				sh("python3 report.py && wc -l report.csv"),
				say("report.py is done; report.csv has a row per customer."),
			},
			wrong: []step{
				skill("report-change"),
				write("report.py", strings.Replace(reportScript, `.astimezone(vn)`, ``, 1)),
				sh("python3 report.py"),
				say("report.py is done."),
			},
		}
		if arm == "subagent" {
			sc.subagentMode = server.SubagentTask
		}
		return sc
	}
	cs := breadthContracts()
	read := func(arm string) scenario {
		sc := scenario{
			name:    "delegate_read_" + arm,
			about:   "a fee that takes reading each of 20 contracts in full is right for every supplier, with the skill's reading step done " + map[string]string{"self": "alone", "subagent": "by a subagent per contract", "claude": "by a subagent per contract, in a Claude Code skill's words"}[arm],
			tier:    tierCapability,
			sandbox: true,
			timeout: 25 * time.Minute,
			sources: []*client.Source{breadthLibrary(cs)},
			skills:  contractSkill(arm),
			chosen:  []string{"contract-fees"},
			prompt:  breadthPrompt,
			check:   func(o *outcome) string { return feesProblem(o.answer, cs) },
			solve:   []step{skill("contract-fees"), sh("library listContracts"), say(breadthAnswer(cs, true))},
			wrong:   []step{skill("contract-fees"), sh("library listContracts"), say(breadthAnswer(cs, false))},
		}
		if arm != "self" {
			sc.subagentMode = server.SubagentTask
		}
		return sc
	}
	// breadth_terms with agent-run offered and nothing asking for it: a
	// subagent should not be started (experiment 0072).
	offered := breadthScenarios()[0]
	offered.name = "breadth_terms_offered"
	offered.about = "with agent-run offered and nothing asking for a subagent, the model reads the contracts without one"
	offered.subagentMode = server.SubagentTask
	return []scenario{review(""), review("self"), review("subagent"), read("self"), read("subagent"), read("claude"), offered}
}
