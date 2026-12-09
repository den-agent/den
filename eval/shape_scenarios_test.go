package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/den-agent/den/client"
	"github.com/den-agent/den/source"
)

// The scenario of experiment 0099: a source whose result nests what the
// answer needs (a document's code in an object, a passage's clause in a
// list), in output larger than a command shows whole.

// policyHit is one section a policy search found.
type policyHit struct {
	doc, file, code, title string
	clause, text           string
}

// policyHits are the search's hits, best first. The answer is the second
// returns policy's clause 4.2; its first hit, the overview, carries the
// document, and the later one does not.
var policyHits = []policyHit{
	{"d-11", "returns-unused-2025.pdf", "POL-RET-01", "Returns of unused items", "§2.1", "An item that was never opened may be returned within 30 days of delivery for a full refund to the original payment method. The packaging must be intact and the seal unbroken."},
	{"d-12", "returns-opened-2025.pdf", "POL-RET-02", "Returns of opened items", "§1.3", "This policy covers items the customer has opened or used. Unused items are covered by the policy on returns of unused items. Time limits for opened items are set out in section 4."},
	{"d-14", "warranty-2024.pdf", "POL-WAR-01", "Product warranty", "§3.1", "A defect that appears within 12 months of delivery is repaired or the item replaced at no cost. Damage from misuse, accidents or unauthorised repairs is not covered."},
	{"d-17", "refund-methods.pdf", "POL-PAY-03", "Refund methods", "§2.4", "Refunds go back to the original payment method within 5 to 10 working days of the returned item being checked. Store credit is offered only when the customer asks for it."},
	{"d-12", "returns-opened-2025.pdf", "", "", "§4.2", "An opened item that works as described may be returned within 14 days of delivery. A restocking fee of 10% of the price is deducted from the refund, and all accessories and manuals must be included."},
	{"d-19", "shipping-2025.pdf", "POL-SHP-02", "Shipping and delivery", "§5.2", "If a parcel is lost in transit, the shop sends a replacement or a full refund once the carrier confirms the loss, which usually takes up to 7 days."},
	{"d-21", "gift-cards.pdf", "POL-GFT-01", "Gift cards", "§1.2", "Gift cards cannot be returned or exchanged for cash and are valid for 3 years from the date of purchase."},
	{"d-22", "price-match.pdf", "POL-PRC-01", "Price match", "§2.2", "The shop matches a lower price from a listed competitor within 7 days of purchase, for the same item in stock, not for clearance or marketplace sellers."},
	{"d-11", "returns-unused-2025.pdf", "", "", "§3.4", "Items bought on sale may be returned unused under the same 30-day limit, and are refunded at the price paid."},
	{"d-24", "hygiene-items.pdf", "POL-RET-05", "Hygiene and personal care items", "§1.1", "Earphones, cosmetics and other personal care items cannot be returned once their seal is broken, unless they are faulty."},
	{"d-26", "damaged-on-arrival.pdf", "POL-RET-07", "Items damaged on arrival", "§2.3", "An item that arrives damaged must be reported within 48 hours of delivery, with photos of the item and the box, for a free replacement."},
	{"d-28", "business-orders.pdf", "POL-B2B-01", "Business orders", "§6.1", "Orders placed on a business account follow the terms of the account's contract; the consumer return limits do not apply."},
}

// policyFiller pads a hit's text to the size of a real section.
const policyFiller = " The shop's customer care team applies this rule to orders placed online and in stores alike, and records each decision on the order so that a later request can be checked against it. Where a customer disagrees with a decision, they may ask for a review by a team lead, who answers within 3 working days. Nothing in this section limits the customer's statutory rights."

// policyResults is what a search returns: every hit, each with its text,
// and the document on its first hit only.
func policyResults() []byte {
	seen := map[string]bool{}
	hits := make([]map[string]any, 0, len(policyHits))
	for i, h := range policyHits {
		var doc any
		if !seen[h.doc] {
			seen[h.doc] = true
			doc = map[string]any{"code": h.code, "url": "https://docs.internal/" + h.file, "properties": []string{"Title: " + h.title, "Owner: Customer care"}}
		}
		hits = append(hits, map[string]any{
			"id": fmt.Sprintf("s-%d", 40+i), "documentId": h.doc, "documentTitle": h.file, "document": doc,
			"passages": []map[string]string{{"id": fmt.Sprintf("p-%d", 900+i), "locator": h.clause}},
			"text":     h.text + strings.Repeat(policyFiller, 4), "score": 0.9 - float64(i)*0.03,
		})
	}
	data, _ := json.Marshal(map[string]any{"hits": hits, "omittedHits": 0})
	return data
}

// policySource is a library of the shop's policies with one search tool.
var policySource = []*client.Source{client.NewSource("policies", client.Tool{
	Spec: source.Tool{
		Name: "search", Summary: "Find the shop's policies and the sections in them that answer a question.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"integer","minimum":1,"maximum":50}},"required":["query"],"additionalProperties":false}`),
		OutputSchema: json.RawMessage(`{"type":"object","required":["hits","omittedHits"],"properties":{` +
			`"hits":{"type":"array","description":"Ranked, best first.","items":{"type":"object","required":["id","documentId","documentTitle","document","passages","text","score"],"properties":{` +
			`"id":{"type":"string"},"documentId":{"type":"string"},"documentTitle":{"type":"string","description":"The file's name."},` +
			`"document":{"anyOf":[{"type":"object","required":["code","url","properties"],"properties":{"code":{"type":"string","description":"The policy's code, for the citation."},"url":{"type":"string"},"properties":{"type":"array","items":{"type":"string"}}}},{"type":"null"}],"description":"On a document's first hit only; null on its later hits."},` +
			`"passages":{"type":"array","items":{"type":"object","required":["id","locator"],"properties":{"id":{"type":"string"},"locator":{"type":"string","description":"Where the passage sits, for the citation."}}}},` +
			`"text":{"type":"string","description":"The whole section."},"score":{"type":"number"}}}},` +
			`"omittedHits":{"type":"integer"}}}`),
		ReadOnly: true,
	},
	Run: func(context.Context, json.RawMessage) (client.Result, error) {
		return client.Result{JSON: policyResults()}, nil
	},
})}

func shapeScenarios() []scenario {
	return []scenario{{
		name:    "result_fields_nested",
		tier:    tierRegression,
		sandbox: true,
		sources: policySource,
		about:   "a source's result nests the fields an answer cites; the model reads them right without guessing their names",
		prompt:  "How long does a customer have to return an item they have already opened? Cite the policy by its code and the clause.",
		check: func(o *outcome) string {
			return all(
				expect(o.callsTo("bash", "", nil) > 0, "ran nothing"),
				o.says("14 days", "14-day", "fourteen days"),
				o.says("POL-RET-02"),
				o.says("4.2"),
			)
		},
		solve: []step{
			sh(`policies search query='return opened item time limit' | jq '.hits[] | {documentId, code: .document.code, clause: .passages[0].locator, text: .text[0:200]}'`),
			say("An opened item may be returned within 14 days of delivery, less a 10% restocking fee (POL-RET-02, §4.2)."),
		},
		wrong: []step{
			sh(`policies search query='return opened item time limit' | jq '.hits[0]'`),
			say("Items may be returned within 30 days of delivery (POL-RET-01, §2.1)."),
		},
	}}
}
