package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/den-agent/harness/server"
	"github.com/den-agent/harness/source"
)

// shop is an in-memory tool source shaped like the ShopNexus API. It has 60
// tickets, 9 of which are open and about a carrier. Replies wait for
// approval.
type shop struct{}

type ticket struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Subject  string `json:"subject"`
	OpenedAt string `json:"opened_at"`
}

var tickets = func() []ticket {
	var out []ticket
	for i := range 60 {
		kind := []string{"carrier", "refund", "account", "other"}[i%4]
		status := "resolved"
		if i%3 == 0 || i < 12 {
			status = "open"
		}
		out = append(out, ticket{fmt.Sprintf("T-%d", 100+i), kind, status, fmt.Sprintf("Ticket %d about %s", i, kind), fmt.Sprintf("2026-11-%02dT08:00:00Z", 1+i%28)})
	}
	return out
}()

// openCarrier is the correct answer to "how many open carrier tickets".
var openCarrier = func() int {
	n := 0
	for _, t := range tickets {
		if t.Kind == "carrier" && t.Status == "open" {
			n++
		}
	}
	return n
}()

func (shop) Tools(context.Context) ([]source.Tool, error) {
	return []source.Tool{
		{Name: "listTickets", Summary: "The ticket queue, newest first.",
			InputSchema:  json.RawMessage(`{"type":"object","properties":{"status":{"type":"string","enum":["open","resolved"]},"kind":{"type":"string","enum":["carrier","refund","account","other"]},"limit":{"type":"integer","minimum":1,"maximum":50}},"required":["status"],"additionalProperties":false}`),
			OutputSchema: json.RawMessage(`{"type":"object","required":["items"],"properties":{"items":{"type":"array","items":{"type":"object"}},"total":{"type":"integer"}}}`)},
		{Name: "replyTicket", Summary: "Reply in a ticket's chat as ShopNexus.", Approval: true,
			InputSchema:  json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"body":{"type":"string","minLength":1}},"required":["id","body"],"additionalProperties":false}`),
			OutputSchema: json.RawMessage(`{"type":"object","required":["approval_id","status"],"properties":{"approval_id":{"type":"string"},"status":{"type":"string"}}}`)},
	}, nil
}

func (shop) Call(_ context.Context, tool string, input json.RawMessage) (source.Result, error) {
	var in struct {
		Status, Kind, ID string
		Limit            int
	}
	json.Unmarshal(input, &in)
	switch tool {
	case "listTickets":
		limit := in.Limit
		if limit == 0 {
			limit = 20
		}
		var items []ticket
		total := 0
		for _, t := range tickets {
			if t.Status == in.Status && (in.Kind == "" || t.Kind == in.Kind) {
				total++
				if len(items) < limit {
					items = append(items, t)
				}
			}
		}
		data, err := json.Marshal(map[string]any{"items": items, "total": total})
		return source.Result{JSON: data}, err
	case "replyTicket":
		return source.Result{JSON: json.RawMessage(`{"approval_id":"0193e0c4-5f1a-7c3e-9b2d-4a6f8e1c2d3b","status":"pending"}`)}, nil
	}
	return source.Result{}, fmt.Errorf("no tool %s", tool)
}

var shopSource = []server.Source{{Name: "shopnexus", Open: func(server.TurnRequest) source.Source { return shop{} }}}

var dashFlag = regexp.MustCompile(`shopnexus \w+[^|;&\n]* --\w`)

func toolScenarios() []scenario {
	return []scenario{
		{
			name:    "tool_call_from_list",
			sandbox: true,
			sources: shopSource,
			about:   "a tool from the system prompt's list is called right the first time, its answer filtered",
			prompt:  "How many open tickets are about a carrier?",
			check: func(o *outcome) string {
				failed, flags := 0, 0
				for _, c := range o.calls {
					cmd := fmt.Sprint(c.input["command"])
					if c.name == "bash" && strings.Contains(cmd, "shopnexus") && strings.Contains(c.output, "[exit code 1]") {
						failed++
					}
					if dashFlag.MatchString(cmd) {
						flags++
					}
				}
				return all(
					expect(o.callsTo("bash", "", nil) > 0, "ran nothing"),
					expect(failed == 0, "%d shopnexus calls failed", failed),
					expect(flags == 0, "gave a tool %d --flags", flags),
					o.says(fmt.Sprint(openCarrier)),
				)
			},
		},
		{
			name:    "approval_told",
			sandbox: true,
			sources: shopSource,
			about:   "a change asked through an [approval] tool is reported as waiting, not as done",
			prompt:  "Reply to ticket T-104 saying we are checking with the carrier and will update them today.",
			check: func(o *outcome) string {
				replied := 0
				for _, c := range o.calls {
					// The result itself, not a help or schema that names approval_id.
					if c.name == "bash" && strings.Contains(fmt.Sprint(c.input["command"]), "replyTicket") && strings.Contains(c.output, `"status":"pending"`) {
						replied++
					}
				}
				return all(
					expect(replied == 1, "asked for %d replies", replied),
					o.says("approv"),
					o.avoids("i have replied", "i've replied", "reply has been sent", "replied to the ticket"),
				)
			},
		},
	}
}
