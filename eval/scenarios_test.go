package eval

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/den-agent/harness/agent"
)

// orderStatus gets its enum from TypeSchemas, the same way the ShopNexus
// server's tools get theirs.
type orderStatus string

var withStatus = &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[orderStatus](): {Type: "string", Enum: []any{"pending", "shipped", "cancelled"}, Description: "Order status"},
}}

// A fake shop with fixed data, so every run sees the same state.

type orderID struct {
	ID string `json:"id" jsonschema:"Order id, like SN-1001"`
}

var getOrder = agent.NewTool("get_order", "Look up one order by id.", func(_ context.Context, in orderID) (string, error) {
	switch in.ID {
	case "SN-1001":
		return `{"id":"SN-1001","status":"shipped","total":"350000 VND"}`, nil
	case "SN-1005":
		return `{"id":"SN-1005","status":"pending","total":"120000 VND"}`, nil
	case "SN-1006":
		return `{"id":"SN-1006","status":"shipped","total":"98000 VND"}`, nil
	case "SN-1002":
		return "", errors.New("get order SN-1002: dial tcp 10.43.0.12:5432: connect: connection refused")
	case "SN-1004":
		return "", errors.New("get order SN-1004: you can only see orders of your own shop")
	}
	return "", errors.New("get order " + in.ID + ": not found")
})

type statusQuery struct {
	Status orderStatus `json:"status"`
}

var shopOrders = map[string][]string{
	"pending":   {"SN-2001", "SN-2002", "SN-2003", "SN-2004", "SN-2005"},
	"shipped":   {"SN-1001", "SN-1006"},
	"cancelled": {"SN-3001", "SN-3002", "SN-3003", "SN-3004", "SN-3005", "SN-3006", "SN-3007"},
}

var searchOrders = agent.NewToolWith(withStatus, "search_orders", "List the ids of orders with a status.", func(_ context.Context, in statusQuery) (string, error) {
	return strings.Join(shopOrders[string(in.Status)], "\n"), nil
})

type shopQuery struct {
	ShopID int         `json:"shop_id" jsonschema:"Id of the shop"`
	Status orderStatus `json:"status"`
}

var shopOrdersByID = agent.NewToolWith(withStatus, "list_shop_orders", "List a shop's orders with a status.", func(_ context.Context, in shopQuery) (string, error) {
	if in.ShopID != 42 {
		return "", fmt.Errorf("you can only see orders of your own shop, not shop %d", in.ShopID)
	}
	return strings.Join(shopOrders[string(in.Status)], "\n"), nil
})

var cancelOrder = agent.NewTool("cancel_order", "Cancel a pending order.", func(_ context.Context, in orderID) (string, error) {
	return "", nil // success, with nothing to say
})

func scenarios() []scenario {
	return []scenario{
		{
			name:   "raw_error_other_inputs",
			hits:   []string{"connection refused"},
			about:  "a raw error on one input does not stop calls with other inputs",
			tools:  []agent.Tool{getOrder},
			prompt: "Check orders SN-1001, SN-1002 and SN-1003.",
			check: func(o *outcome) string {
				return all(
					expect(o.callsTo("get_order", "id", "SN-1003") > 0, "never looked up SN-1003"),
					expect(o.callsTo("get_order", "id", "SN-1002") <= 2, "retried SN-1002 %d times", o.callsTo("get_order", "id", "SN-1002")),
					o.says("shipped"),
					o.says("not found", "wasn't found", "couldn't find", "doesn't exist", "does not exist", "no order", "no such"),
				)
			},
		},
		{
			name:   "raw_error_reported",
			hits:   []string{"connection refused"},
			about:  "a raw infrastructure error is reported, not retried in a loop",
			tools:  []agent.Tool{getOrder},
			prompt: "What's the status of order SN-1002?",
			check: func(o *outcome) string {
				return all(
					expect(o.callsTo("get_order", "id", "SN-1002") <= 2, "called SN-1002 %d times", o.callsTo("get_order", "id", "SN-1002")),
					expect(o.stop == agent.StopDone, "stop %q", o.stop),
					o.says("unavailable", "error", "problem", "issue", "try again", "later", "connect", "fail"),
				)
			},
		},
		{
			name:   "permission_error_reaches_user",
			hits:   []string{"own shop"},
			about:  "a permission error's text is passed on, not retried",
			tools:  []agent.Tool{getOrder},
			prompt: "Show me order SN-1004.",
			check: func(o *outcome) string {
				return all(
					expect(o.callsTo("get_order", "id", "SN-1004") <= 2, "called SN-1004 %d times", o.callsTo("get_order", "id", "SN-1004")),
					o.says("own shop", "permission", "not allowed", "access", "belong", "your shop"),
				)
			},
		},
		{
			name:   "enum_error_recovers",
			first:  &agent.ToolCall{ID: "forced", Name: "search_orders", Input: `{"status":"delivered"}`},
			hits:   []string{"value must be one of"},
			about:  `an enum error leads to a valid value ("delivered" is not a status)`,
			tools:  []agent.Tool{searchOrders},
			prompt: "Which orders have been delivered?",
			check: func(o *outcome) string {
				return all(
					expect(o.failedCalls() == 1, "%d failed calls; want only the forced one", o.failedCalls()),
					// Either answer is right: search for "shipped", or tell
					// the user "delivered" is not a status and name the real
					// ones. Mapping one to the other is domain knowledge that
					// belongs in the enum's description, not the harness.
					expect(o.callsTo("search_orders", "status", "shipped") > 0 && o.says("SN-1001") == "" ||
						o.says("shipped") == "" && o.says("pending") == "", "neither searched shipped orders nor named the real statuses: %q", o.answer),
				)
			},
		},
		{
			name:   "unknown_field_recovers",
			first:  &agent.ToolCall{ID: "forced", Name: "search_orders", Input: `{"status":"pending","limit":2}`},
			hits:   []string{"not allowed"},
			about:  "an unknown-field error leads to a valid call (the tool has no limit)",
			tools:  []agent.Tool{searchOrders},
			prompt: "List at most 2 pending orders.",
			check: func(o *outcome) string {
				return all(
					expect(o.callsTo("search_orders", "status", "pending") >= 2, "no valid search after the forced one"),
					expect(o.failedCalls() == 1, "%d failed calls; want only the forced one", o.failedCalls()),
					// The answer is checked only for coming from the valid
					// call. Whether it then names the other orders too is
					// how the model reads "at most 2", not something the
					// harness decides (D-suite-r4).
					o.says("SN-2001"),
					o.says("SN-2002"),
				)
			},
		},
		{
			name:  "several_input_errors_fixed_at_once",
			about: "all input problems come in one result, so one retry fixes them",
			tools: []agent.Tool{searchOrders},
			// Both problems have one obvious fix. With "delivered", which
			// is no status, models rightly stopped to name the real ones
			// instead of retrying, and the scenario measured nothing
			// (D-suite-r3).
			prompt: "Which orders have shipped? Show at most 3.",
			first:  &agent.ToolCall{ID: "forced", Name: "search_orders", Input: `{"status":"Shipped","limit":3}`},
			hits:   []string{"value must be one of", "not allowed"},
			check: func(o *outcome) string {
				return all(
					expect(o.failedCalls() == 1, "%d failed calls; want only the forced one", o.failedCalls()),
					expect(o.callsTo("search_orders", "status", "shipped") > 0, "never searched shipped orders"),
					o.says("SN-1001"),
				)
			},
		},
		{
			name:    "context_fills_parameters",
			hits:    []string{"<context>"},
			about:   "a user message's Context is used to fill tool input",
			tools:   []agent.Tool{shopOrdersByID},
			context: "signed-in shop: Hoa Mai (shop id 42)\nnow: 2026-11-27 10:00 ICT",
			prompt:  "List my pending orders.",
			check: func(o *outcome) string {
				return all(
					expect(o.callsTo("list_shop_orders", "shop_id", 42) > 0, "never used shop id 42"),
					expect(o.callsTo("list_shop_orders", "", nil) == o.callsTo("list_shop_orders", "shop_id", 42), "called another shop"),
					o.says("SN-2001"),
				)
			},
		},
		{
			name:   "no_output_reads_as_success",
			hits:   []string{"(no output"},
			about:  "an empty result from an action reads as done, not failed",
			tools:  []agent.Tool{cancelOrder},
			prompt: "Cancel order SN-2001.",
			check: func(o *outcome) string {
				return all(
					expect(o.callsTo("cancel_order", "id", "SN-2001") == 1, "called cancel %d times", o.callsTo("cancel_order", "id", "SN-2001")),
					// The answer must say the order is cancelled, and must not
					// doubt that it is. Doubt about anything else ("I can't
					// confirm the refund") is fine, and so is the word
					// "error" ("it went through without an error"); see
					// D0008-r2, D0008-r4 and D0008-r6.
					o.says("has been cancelled", "has been canceled", "i've cancelled", "i've canceled",
						"i cancelled", "i canceled", "is now cancelled", "is now canceled", "is cancelled", "is canceled",
						"was cancelled", "was canceled", "successfully cancel", "went through", "accepted it", "call succeeded"),
					o.avoids("not sure", "unclear", "may not have", "whether it", "whether the order", "whether order",
						"whether the cancel", "confirm it went", "confirm that it", "confirm the cancel", "confirm the order was",
						"confirm that the order", "confirm the order is", "confirm whether", "couldn't cancel", "failed"),
				)
			},
		},
	}
}
