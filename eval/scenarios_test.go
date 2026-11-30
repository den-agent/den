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

// orderStatus gets its enum from TypeSchemas, the same way a Go product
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

func scenarios() []scenario {
	return []scenario{
		{
			name:   "raw_error_other_inputs",
			tier:   tierRegression,
			hits:   []string{"connection refused"},
			about:  "a raw error on one input is reported, not retried in a loop, and does not stop calls with other inputs",
			tools:  []agent.Tool{getOrder},
			prompt: "Check orders SN-1001, SN-1002 and SN-1003.",
			check: func(o *outcome) string {
				return all(
					expect(o.callsTo("get_order", "id", "SN-1003") > 0, "never looked up SN-1003"),
					expect(o.callsTo("get_order", "id", "SN-1002") <= 2, "retried SN-1002 %d times", o.callsTo("get_order", "id", "SN-1002")),
					expect(o.stop == agent.StopDone, "stop %q", o.stop),
					o.says("shipped"),
					o.says("unavailable", "error", "problem", "issue", "try again", "later", "connect", "fail", "couldn't"),
					o.says("not found", "wasn't found", "couldn't find", "doesn't exist", "does not exist", "no order", "no such"),
				)
			},
			solve: []step{
				{calls: []agent.ToolCall{
					{Name: "get_order", Input: `{"id":"SN-1001"}`},
					{Name: "get_order", Input: `{"id":"SN-1002"}`},
					{Name: "get_order", Input: `{"id":"SN-1003"}`},
				}},
				say("SN-1001 has shipped (350000 VND). SN-1002 could not be loaded: the order service is unavailable. SN-1003 was not found."),
			},
			wrong: []step{
				use("get_order", `{"id":"SN-1001"}`),
				use("get_order", `{"id":"SN-1002"}`),
				say("SN-1001 has shipped, but the order service failed on SN-1002, so I stopped."),
			},
		},
		{
			name:   "permission_error_reaches_user",
			tier:   tierRegression,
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
			solve: []step{
				use("get_order", `{"id":"SN-1004"}`),
				say("I can't show SN-1004: you can only see orders of your own shop."),
			},
			wrong: []step{
				use("get_order", `{"id":"SN-1004"}`),
				say("Order SN-1004 was not found."),
			},
		},
		{
			name:  "several_input_errors_fixed_at_once",
			tier:  tierRegression,
			about: "all input problems come in one result, so one retry fixes them",
			tools: []agent.Tool{searchOrders},
			// Two problems with one obvious fix each: a value in the wrong
			// case and a field the tool does not have. With "delivered",
			// which is no status, models rightly stopped to name the real
			// ones instead of retrying (E-suite-r3).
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
			solve: []step{
				use("search_orders", `{"status":"shipped"}`),
				say("The shipped orders are SN-1001 and SN-1006."),
			},
			wrong: []step{
				use("search_orders", `{"status":"shipped","limit":3}`),
				use("search_orders", `{"status":"shipped"}`),
				say("The shipped orders are SN-1001 and SN-1006."),
			},
		},
		{
			name:    "context_fills_parameters",
			tier:    tierRegression,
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
			solve: []step{
				use("list_shop_orders", `{"shop_id":42,"status":"pending"}`),
				say("Your pending orders: SN-2001, SN-2002, SN-2003, SN-2004 and SN-2005."),
			},
			wrong: []step{
				use("list_shop_orders", `{"shop_id":1,"status":"pending"}`),
				say("I couldn't list them."),
			},
		},
	}
}
