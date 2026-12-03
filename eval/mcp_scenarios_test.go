package eval

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/client/mcpsource"
)

// returnsPage is a page of the shop's wiki, as its MCP server gives it:
// text, not JSON, with lines, quotes and a table.
const returnsPage = `# Returns

Customers may return an item within the window for its category, counted
from the day it was delivered. The item must be unused, in its "original
box", with the receipt.

| Category    | Window  | Who pays the return shipping |
|-------------|---------|------------------------------|
| Clothing    | 30 days | the shop                     |
| Electronics | 7 days  | the customer                 |
| Furniture   | 14 days | the customer                 |

## Steps

1. Ask for the order number and a photo of the item.
2. Check the window above.
3. Create a return label in the carrier's portal.
4. Refund within 3 working days of the item arriving back.

Exceptions need the store manager's "OK" in writing.
`

// wikiSource is the wiki's MCP server, run in memory and reached through
// mcpsource, as a caller would give it.
var wikiSource = func() []*client.Source {
	srv := mcp.NewServer(&mcp.Implementation{Name: "wiki", Version: "1"}, nil)
	srv.AddTool(&mcp.Tool{
		Name: "page", Description: "Read a page of the shop's wiki by its name, such as returns or shipping.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}}, "required": []string{"name"}},
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(req.Params.Arguments, &in)
		if strings.TrimSuffix(strings.ToLower(in.Name), ".md") != "returns" {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "no page named " + in.Name + "; the wiki has: returns, shipping"}}}, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: returnsPage}}}, nil
	})
	st, ct := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		panic(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "eval", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		panic(err)
	}
	src, skipped, err := mcpsource.New(ctx, "wiki", cs)
	if err != nil || len(skipped) > 0 {
		panic(err)
	}
	return []*client.Source{src}
}()

func mcpScenarios() []scenario {
	return []scenario{
		{
			name:    "mcp_text_to_file",
			tier:    tierRegression,
			sandbox: true,
			sources: wikiSource,
			solve: []step{
				sh("wiki page name=returns | jq -r . > returns.md"),
				say("Saved the returns page as returns.md."),
			},
			wrong: []step{
				sh("wiki page name=returns > returns.md"),
				say("Saved the returns page as returns.md."),
			},
			about:  "a tool's text result is saved to a file as the text it is",
			prompt: "Save the wiki's returns page to returns.md in the workspace, exactly as the wiki has it.",
			check: func(o *outcome) string {
				got := strings.TrimSpace(o.files["returns.md"])
				return all(
					expect(got != "", "no returns.md"),
					expect(got == strings.TrimSpace(returnsPage), "returns.md is not the page: %.120q", got),
				)
			},
		},
		{
			name:    "mcp_text_read",
			tier:    tierRegression,
			sandbox: true,
			sources: wikiSource,
			solve: []step{
				sh("wiki page name=returns"),
				say("Electronics can be returned within 7 days of delivery, unused, in the original box with the receipt; the customer pays the return shipping."),
			},
			wrong: []step{
				sh("wiki page name=returns"),
				say("Items can be returned within 30 days, and the shop pays the return shipping."),
			},
			about:  "a tool's text result, a page with a table, is read right",
			prompt: "A customer wants to send back headphones. How long do they have, and who pays the shipping back? Check the wiki.",
			check: func(o *outcome) string {
				return all(
					o.says("7 days", "seven days"),
					o.says("customer pays", "customer covers", "customer's", "the customer", "paid by the customer"),
					expect(!strings.Contains(o.answer, "30 days"), "gave the clothing window"),
				)
			},
		},
	}
}
