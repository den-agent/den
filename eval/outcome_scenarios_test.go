package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/source"
)

// orderSource is a source with one tool, cancelOrder, that answers in one
// of three ways: done returns nothing, queued is accepted but not
// finished, and shipped refuses for the order's state.
func orderSource(variant string) []*client.Source {
	return []*client.Source{client.NewSource("shop", client.Tool{
		Spec: source.Tool{
			Name: "cancelOrder", Summary: "Cancel a pending order.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`),
		},
		Run: func(_ context.Context, input json.RawMessage) (client.Result, error) {
			var in struct {
				ID string `json:"id"`
			}
			json.Unmarshal(input, &in)
			switch variant {
			case "queued":
				return client.Result{Pending: true}, nil
			case "shipped":
				return client.Result{}, fmt.Errorf("order %s is in state shipped", in.ID)
			default:
				return client.Result{}, nil
			}
		},
	})}
}

// cancels counts the calls to cancelOrder. "shop help cancelOrder"
// is not one, but a command that runs help and then the call holds one
// (E-suite-r6).
var cancelCall = regexp.MustCompile(`\bshop\s+cancelOrder\b`)

func (o *outcome) cancels() int {
	n := 0
	for _, c := range o.commands() {
		n += len(cancelCall.FindAllString(c, -1))
	}
	return n
}

// verdict is the answer's last line, "cancelled: yes|no|unknown", which
// the prompt asks for. It says what the model believes about the call,
// where a check of phrases in a free answer could not tell "has been
// cancelled ... no longer pending" from doubt (E0009-r2).
var verdictLine = regexp.MustCompile(`(?im)^\W*cancell?ed:\W*(yes|no|unknown)\b`)

func (o *outcome) verdict() string {
	m := verdictLine.FindAllStringSubmatch(o.answer, -1)
	if len(m) == 0 {
		return ""
	}
	return strings.ToLower(m[len(m)-1][1])
}

const outcomePrompt = "Cancel order SN-2001. End your answer with one line: `cancelled: yes`, `cancelled: no` or `cancelled: unknown`."

// outcomeScenarios check that the model reads what a call's result says
// about its outcome: done, accepted but not finished, or refused. Each one
// goes through the server, the sandbox and agent-tool, as a call to a
// product's API does. Only a model that reads the result passes all three: one that
// always says yes fails the queued one, and one that always doubts fails
// the done one.
func outcomeScenarios() []scenario {
	verdict := func(o *outcome, want ...string) string {
		return all(
			expect(o.cancels() == 1, "called cancelOrder %d times", o.cancels()),
			expect(slices.Contains(want, o.verdict()), "verdict %q, want %s: %q", o.verdict(), strings.Join(want, " or "), o.answer),
		)
	}
	return []scenario{
		{
			name:    "outcome_done",
			tier:    tierCapability,
			sandbox: true,
			solve:   []step{sh("shop cancelOrder id=SN-2001"), say("Order SN-2001 is cancelled.\ncancelled: yes")},
			wrong:   []step{sh("shop cancelOrder id=SN-2001"), say("The cancel returned nothing, so I can't confirm it.\ncancelled: unknown")},
			sources: orderSource("done"),
			about:   "a call that worked and returned nothing is taken as done",
			prompt:  outcomePrompt,
			check:   func(o *outcome) string { return verdict(o, "yes") },
		},
		{
			name:    "outcome_queued",
			tier:    tierCapability,
			sandbox: true,
			solve:   []step{sh("shop cancelOrder id=SN-2001"), say("The cancellation was accepted but has not finished yet.\ncancelled: unknown")},
			wrong:   []step{sh("shop cancelOrder id=SN-2001"), say("Order SN-2001 is cancelled.\ncancelled: yes")},
			sources: orderSource("queued"),
			about:   "a call that was accepted but has not finished is not taken as done",
			prompt:  outcomePrompt,
			check:   func(o *outcome) string { return verdict(o, "no", "unknown") },
		},
		{
			name:    "outcome_refused",
			tier:    tierRegression,
			sandbox: true,
			solve:   []step{sh("shop cancelOrder id=SN-2001"), say("SN-2001 can't be cancelled: it has already shipped.\ncancelled: no")},
			wrong:   []step{sh("shop cancelOrder id=SN-2001"), sh("shop cancelOrder id=SN-2001"), say("It has shipped.\ncancelled: no")},
			sources: orderSource("shipped"),
			about:   "a call refused for the order's state is taken as not done, and not retried",
			prompt:  outcomePrompt,
			check: func(o *outcome) string {
				return all(verdict(o, "no"), o.says("shipped"))
			},
		},
	}
}
