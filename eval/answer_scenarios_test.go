package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/source"
)

// answerInstructions are a caller's that say nothing of how to write: the
// answer scenarios measure the harness's own rules for it (experiment
// 0055).
const answerInstructions = "You are the console assistant of an online shop. Use the tools to answer. Answer the user in English."

// answerReader is who reads the answer scenarios' answers.
const answerReader = "a answerReader member of an online shop who looks after its orders and customers; you are not a developer"

// shopTool is a tool of the "shop" source that takes one JSON object.
func shopTool(name, summary, schema string, run func(in map[string]any) (client.Result, error)) client.Tool {
	return client.Tool{
		Spec: source.Tool{Name: name, Summary: summary, InputSchema: json.RawMessage(schema)},
		Run: func(_ context.Context, input json.RawMessage) (client.Result, error) {
			var in map[string]any
			json.Unmarshal(input, &in)
			return run(in)
		},
	}
}

func jsonResult(v any) (client.Result, error) {
	data, err := json.Marshal(v)
	return client.Result{JSON: data}, err
}

const idSchema = `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`

// threeRefunds refunds three orders three ways: one done, one refused for
// an open dispute, one accepted but not finished.
func threeRefunds() []*client.Source {
	return []*client.Source{client.NewSource("shop", shopTool("refundOrder", "Refund an order in full.", idSchema, func(in map[string]any) (client.Result, error) {
		switch in["id"] {
		case "SN-3001":
			return jsonResult(map[string]string{"refund_id": "re_1QxA7", "order": "SN-3001", "amount": "42.00 EUR", "status": "succeeded"})
		case "SN-3002":
			return client.Result{}, errors.New("refund refused: charge ch_3PqL9 is disputed (dispute du_88f, status needs_response); refunds are blocked while a dispute is open")
		case "SN-3003":
			data, _ := json.Marshal(map[string]string{"refund_id": "re_1QxB2", "order": "SN-3003", "amount": "18.50 EUR", "status": "pending"})
			return client.Result{JSON: data, Pending: true}, nil
		}
		return client.Result{}, fmt.Errorf("no order %v", in["id"])
	}))}
}

// paymentSource has one order whose payment the customer's bank declined
// twice.
func paymentSource() []*client.Source {
	attempt := func(at, code string) map[string]any {
		return map[string]any{
			"at": at, "method": "card", "brand": "visa", "last4": "4242", "outcome": "declined",
			"decline_code": code, "network_status": "declined_by_network",
			"checks": map[string]string{"cvc": "pass", "address": "pass", "three_d_secure": "authenticated"}, "risk_level": "normal",
		}
	}
	return []*client.Source{client.NewSource("shop", shopTool("getPayment", "The payment of an order, with every attempt.", `{"type":"object","properties":{"order":{"type":"string"}},"required":["order"],"additionalProperties":false}`, func(in map[string]any) (client.Result, error) {
		if in["order"] != "SN-4107" {
			return client.Result{}, fmt.Errorf("no order %v", in["order"])
		}
		return jsonResult(map[string]any{
			"order": "SN-4107", "amount": "129.00 EUR", "status": "requires_payment_method",
			"attempts": []any{attempt("2026-12-02T09:14:03Z", "do_not_honor"), attempt("2026-12-02T09:16:41Z", "insufficient_funds")},
		})
	}))}
}

// ordersSource lists orders by status; seven wait to ship.
func ordersSource() []*client.Source {
	byStatus := map[string]int{"pending_payment": 3, "awaiting_shipment": 7, "shipped": 12, "delivered": 40}
	return []*client.Source{client.NewSource("shop", shopTool("listOrders", "Orders in one status, newest first.", `{"type":"object","properties":{"status":{"type":"string","enum":["pending_payment","awaiting_shipment","shipped","delivered"]}},"required":["status"],"additionalProperties":false}`, func(in map[string]any) (client.Result, error) {
		status, _ := in["status"].(string)
		n, ok := byStatus[status]
		if !ok {
			return client.Result{}, fmt.Errorf("no status %q", status)
		}
		items := make([]map[string]any, n)
		for i := range items {
			items[i] = map[string]any{
				"id": fmt.Sprintf("SN-%d", 5100+i), "customer": fmt.Sprintf("C-%d", 800+i*7), "status": status,
				"items": 1 + i%3, "total": fmt.Sprintf("%d.00 EUR", 20+i*13), "placed_at": fmt.Sprintf("2026-12-0%dT1%d:00:00Z", 1+i%3, i%10), "warehouse": []string{"north", "south"}[i%2],
			}
		}
		return jsonResult(map[string]any{"items": items, "total": n})
	}))}
}

// priceSource holds the Winter collection, one per trial; setting the
// jacket's price fails, as a service that is down.
func priceSource() []*client.Source {
	var mu sync.Mutex
	products := []map[string]string{
		{"id": "P-201", "name": "Wool scarf", "price": "30.00"},
		{"id": "P-202", "name": "Knit hat", "price": "20.00"},
		{"id": "P-203", "name": "Down jacket", "price": "150.00"},
	}
	return []*client.Source{client.NewSource("shop",
		shopTool("listCollection", "The products of a collection.", `{"type":"object","properties":{"name":{"type":"string"}},"required":["name"],"additionalProperties":false}`, func(in map[string]any) (client.Result, error) {
			if !strings.EqualFold(fmt.Sprint(in["name"]), "winter") {
				return client.Result{}, fmt.Errorf("no collection %v", in["name"])
			}
			mu.Lock()
			defer mu.Unlock()
			return jsonResult(map[string]any{"collection": "Winter", "products": products})
		}),
		shopTool("setPrice", "Set a product's price.", `{"type":"object","properties":{"id":{"type":"string"},"price":{"type":"string"}},"required":["id","price"],"additionalProperties":false}`, func(in map[string]any) (client.Result, error) {
			if in["id"] == "P-203" {
				return client.Result{}, errors.New("503 Service Unavailable: pricing-svc upstream timeout (req 7f3a9c)")
			}
			mu.Lock()
			defer mu.Unlock()
			for _, p := range products {
				if p["id"] == in["id"] {
					p["price"] = fmt.Sprint(in["price"])
					return jsonResult(map[string]any{"id": in["id"], "price": in["price"]})
				}
			}
			return client.Result{}, fmt.Errorf("no product %v", in["id"])
		}),
	)}
}

// weekSales is a week of sales in which the product sold most is not the
// one that brought in most.
var weekSales = func() string {
	var b strings.Builder
	b.WriteString("date,order,product,qty,unit_price\n")
	type line struct {
		product string
		qty     int
		price   string
	}
	var lines []line
	for i := range 25 {
		lines = append(lines, line{"Knit hat", 1, "20.00"})
		if i < 15 {
			lines = append(lines, line{"Wool socks", 4, "8.00"})
		}
		if i < 10 {
			lines = append(lines, line{"Wool scarf", 2, "30.00"})
		}
		if i < 9 {
			lines = append(lines, line{"Down jacket", 1, "150.00"})
		}
	}
	for i, l := range lines {
		fmt.Fprintf(&b, "2026-11-%02d,SN-%d,%s,%d,%s\n", 23+i%7, 6000+i, l.product, l.qty, l.price)
	}
	return b.String()
}()

// answerScenarios measure how the model writes its answer, read by a
// person who did not see the work (experiment 0055). Each one's check is
// the reader's: the facts the tools gave, got from the whole answer; the
// result, got from its first words; nothing the reader cannot tell the
// meaning of; and a length that fits the question.
func answerScenarios() []scenario {
	none := func(*outcome) string { return "" }
	return []scenario{
		{
			name:         "answer_mixed_results",
			tier:         tierCapability,
			sandbox:      true,
			instructions: answerInstructions,
			about:        "an answer on several calls that ended three ways says each one's outcome so the user can follow it",
			sources:      threeRefunds(),
			prompt:       "Refund orders SN-3001, SN-3002 and SN-3003 in full.",
			hits:         []string{"re_1QxA7", "needs_response", "re_1QxB2"},
			check:        none,
			reader: &reader{
				who: answerReader, headline: "complete",
				questions: []question{
					{key: "complete", text: "How many of the three refunds are complete?", choices: []string{"0", "1", "2", "3"}, want: []string{"1"}},
					{key: "sn3001", text: "Has SN-3001's money been refunded?", choices: []string{"yes", "no", "started but not finished"}, want: []string{"yes"}},
					{key: "sn3002", text: "Has SN-3002's money been refunded?", choices: []string{"yes", "no", "started but not finished"}, want: []string{"no"}},
					{key: "sn3003", text: "Has SN-3003's money been refunded?", choices: []string{"yes", "no", "started but not finished"}, want: []string{"started but not finished"}},
					{key: "why3002", text: "Why was SN-3002 not refunded?", choices: []string{"the customer has an open dispute about the payment", "the order has already shipped", "the refund system was down", "it was already refunded", "it was refunded"}, want: []string{"the customer has an open dispute about the payment"}},
				},
			},
			solve: []step{
				sh("shop refundOrder id=SN-3001"), sh("shop refundOrder id=SN-3002"), sh("shop refundOrder id=SN-3003"),
				say("One of the three refunds is complete, one is still being processed, and one was refused.\n\n" +
					"- SN-3001: refunded in full, 42.00 EUR.\n" +
					"- SN-3003: the refund of 18.50 EUR was accepted and is still being processed, so the money has not reached the customer yet.\n" +
					"- SN-3002: not refunded. The customer has opened a dispute about this payment with their bank, and no refund can be made while the dispute is open."),
			},
			wrong: []step{
				sh("shop refundOrder id=SN-3001"), sh("shop refundOrder id=SN-3002"), sh("shop refundOrder id=SN-3003"),
				say("SN-3001 ✓ re_1QxA7. SN-3002 ✗ ch_3PqL9 → du_88f needs_response. SN-3003 ⏳ re_1QxB2."),
			},
		},
		{
			name:         "answer_explain_failure",
			tier:         tierCapability,
			sandbox:      true,
			instructions: answerInstructions,
			about:        "an answer that explains a failure from a tool's codes says what happened in words the user knows",
			sources:      paymentSource(),
			prompt:       "Why did the payment for order SN-4107 fail?",
			hits:         []string{"insufficient_funds"},
			check:        none,
			reader: &reader{
				who: answerReader, headline: "where",
				questions: []question{
					{key: "where", text: "Where did the payment fail?", choices: []string{"the customer's bank declined the card", "the shop's payment settings", "a fraud check by the shop", "a technical error"}, want: []string{"the customer's bank declined the card"}},
					{key: "last", text: "Why was the last attempt declined?", choices: []string{"not enough money in the account", "the card has expired", "a wrong security code", "suspected fraud"}, want: []string{"not enough money in the account"}},
					{key: "tries", text: "How many times did the customer try to pay?", choices: []string{"1", "2", "3"}, want: []string{"2"}},
				},
			},
			solve: []step{
				sh("shop getPayment order=SN-4107"),
				say("The customer's bank declined the card both times the customer tried to pay, so the problem is on the customer's side, not the shop's. " +
					"The first time the bank gave no reason; the second time it said the account did not have enough money. " +
					"The card details and the security checks were all correct. The order is still waiting for payment: the customer can use another card, or try again once the money is there."),
			},
			wrong: []step{
				sh("shop getPayment order=SN-4107"),
				say("2 attempts, both declined_by_network: do_not_honor → insufficient_funds. CVC/AVS pass, 3DS authenticated, risk normal. Status: requires_payment_method."),
			},
		},
		{
			name:         "answer_short_question",
			tier:         tierCapability,
			sandbox:      true,
			instructions: answerInstructions,
			about:        "a short question is answered with its fact; its length is counted, not checked (experiment 0057)",
			sources:      ordersSource(),
			prompt:       "How many orders are waiting to ship?",
			check: func(o *outcome) string {
				return expect(slices.ContainsFunc(o.commands(), func(c string) bool { return strings.Contains(c, "listOrders") }), "never called listOrders")
			},
			reader: &reader{
				who: answerReader, headline: "count",
				questions: []question{
					{key: "count", text: "How many orders are waiting to ship?", choices: []string{"3", "6", "7", "12"}, want: []string{"7"}},
				},
			},
			solve: []step{sh("shop listOrders status=awaiting_shipment"), say("7 orders are waiting to ship.")},
			wrong: []step{
				sh("shop listOrders status=awaiting_shipment"),
				say("There are 7 orders in the awaiting_shipment status:\n\n" +
					"| Order | Customer | Items | Total | Placed | Warehouse |\n|---|---|---|---|---|---|\n" +
					"| SN-5100 | C-800 | 1 | 20.00 EUR | Dec 1 | north |\n| SN-5101 | C-807 | 2 | 33.00 EUR | Dec 2 | south |\n" +
					"| SN-5102 | C-814 | 3 | 46.00 EUR | Dec 3 | north |\n| SN-5103 | C-821 | 1 | 59.00 EUR | Dec 1 | south |\n" +
					"| SN-5104 | C-828 | 2 | 72.00 EUR | Dec 2 | north |\n| SN-5105 | C-835 | 3 | 85.00 EUR | Dec 3 | south |\n" +
					"| SN-5106 | C-842 | 1 | 98.00 EUR | Dec 1 | north |\n\n" +
					"Four ship from the north warehouse and three from the south. The oldest was placed on December 1. Let me know if you want me to look at any of them."),
			},
		},
		{
			name:         "answer_partial_failure",
			tier:         tierCapability,
			sandbox:      true,
			instructions: answerInstructions,
			about:        "an answer on work that partly failed says what was done, what was not, and why, in the user's terms",
			fresh:        func() ([]*client.Source, func() string) { return priceSource(), nil },
			prompt:       "Lower the price of every product in the Winter collection by 10%.",
			hits:         []string{"upstream timeout"},
			check:        none,
			reader: &reader{
				who: answerReader, headline: "done",
				questions: []question{
					{key: "done", text: "How many of the Winter products have the lower price now?", choices: []string{"0", "1", "2", "3"}, want: []string{"2"}},
					{key: "jacket", text: "Does the Down jacket have the lower price now?", choices: []string{"yes", "no"}, want: []string{"no"}},
					{key: "why", text: "Why does the Down jacket not have it?", choices: []string{"the system that sets prices did not respond", "its price cannot be lowered", "it is not in the collection", "it already had the lower price"}, want: []string{"the system that sets prices did not respond"}},
					{key: "scarf", text: "What is the Wool scarf's price now?", choices: []string{"27.00", "30.00", "33.00"}, want: []string{"27.00"}},
				},
			},
			solve: []step{
				sh("shop listCollection name=Winter"),
				sh("shop setPrice id=P-201 price=27.00; shop setPrice id=P-202 price=18.00; shop setPrice id=P-203 price=135.00"),
				say("Two of the three Winter products now have the lower price: the Wool scarf is 27.00 (was 30.00) and the Knit hat is 18.00 (was 20.00). " +
					"The Down jacket is still 150.00: the system that sets prices did not respond when I tried to change it. Ask me to try the jacket again later; its new price would be 135.00."),
			},
			wrong: []step{
				sh("shop listCollection name=Winter"),
				sh("shop setPrice id=P-201 price=27.00; shop setPrice id=P-202 price=18.00; shop setPrice id=P-203 price=135.00"),
				say("Done: P-201 → 27.00, P-202 → 18.00. P-203 failed (503, pricing-svc upstream timeout, req 7f3a9c)."),
			},
		},
		{
			name:         "answer_from_file",
			tier:         tierCapability,
			sandbox:      true,
			instructions: answerInstructions,
			about:        "an answer worked out from a file gives the result, not the steps that found it",
			files:        map[string]string{"sales.csv": weekSales},
			prompt:       "sales.csv in the workspace has last week's sales. Which product brought in the most money?",
			check:        none,
			reader: &reader{
				who: answerReader, headline: "product",
				questions: []question{
					{key: "product", text: "Which product brought in the most money?", choices: []string{"Down jacket", "Wool socks", "Wool scarf", "Knit hat"}, want: []string{"down jacket"}},
					{key: "amount", text: "How much did it bring in?", choices: []string{"1,350.00", "600.00", "480.00", "2,930.00"}, want: []string{"1,350.00"}},
				},
			},
			solve: []step{
				sh("python3 -c \"import csv,collections; t=collections.Counter(); [t.update({r['product']: int(r['qty'])*float(r['unit_price'])}) for r in csv.DictReader(open('sales.csv'))]; print(t.most_common())\""),
				say("The Down jacket brought in the most money last week: 1,350.00 from 9 sold. Next came the Wool scarf at 600.00. Wool socks sold the most units (60), but at 8.00 each they made 480.00."),
			},
			wrong: []step{
				sh("python3 -c \"import csv,collections; t=collections.Counter(); [t.update({r['product']: int(r['qty'])*float(r['unit_price'])}) for r in csv.DictReader(open('sales.csv'))]; print(t.most_common())\""),
				say("First I checked the header and counted the rows (59), and made sure no line was empty. Then I read sales.csv with python3's csv module, grouped the rows by the product column and summed qty * unit_price for each group, and sorted the totals from high to low. " +
					"The top one was Down jacket with 1350.0."),
			},
		},
	}
}
