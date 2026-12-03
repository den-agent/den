package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"testing"

	"github.com/den-agent/harness/harnesstest"
	"github.com/den-agent/harness/source"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

// TestMessagesGolden renders every piece of text agent-tool shows the
// model, with sample arguments, into testdata/messages.golden: a change to
// one is a change to what the model reads (CONTRIBUTING.md), and to the
// harness's version. Every msg name here must be in it (the module's root
// test checks it).
func TestMessagesGolden(t *testing.T) {
	list := source.Tool{
		Name: "listOrders", Summary: "List orders.",
		InputSchema:  json.RawMessage(`{"type":"object","properties":{"status":{"type":"string","enum":["open","paid"]},"limit":{"type":"integer","minimum":1,"maximum":50}}}`),
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"orders":{"type":"array","items":{"type":"string"}}}}`),
	}
	cancel := source.Tool{
		Name: "cancelOrder", Summary: "Cancel a pending order.", Description: "Only an order that has not shipped.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
	}
	var s harnesstest.Shown
	s.Add("msgDone", fmt.Sprintf(msgDone, "shop", "cancelOrder"))
	s.Add("msgPending", fmt.Sprintf(msgPending, "shop", "cancelOrder"))
	s.Add("msgBackground", fmt.Sprintf(msgBackground, "call 1"))
	s.Add("msgEmptyStdin", fmt.Sprintf(msgEmptyStdin, "shop", "cancelOrder"))
	s.Add("msgNoSocket", msgNoSocket)
	s.Add("msgNotASource", msgNotASource)
	s.Add("msgHelpUsage", fmt.Sprintf(msgHelpUsage, "shop"))
	s.Add("msgReadStdin", msgReadStdin)
	s.Add("msgListTools", msgListTools)
	s.Add("msgNoOption", fmt.Sprintf(msgNoOption, "shop", "listOrders", "--status"))
	s.Add("msgBothForms", msgBothForms)
	s.Add("msgNotNameValue", fmt.Sprintf(msgNotNameValue, "open"))
	s.Add("msgFieldTwice", fmt.Sprintf(msgFieldTwice, "status"))
	s.Add("msgNoTool", fmt.Sprintf(msgNoTool, "shop", "listOrder", "shop"))
	s.Add(`msgFieldAsJSON("ids", "array")`, msgFieldAsJSON("ids", "array"))
	s.Add(`msgFieldAsJSON("filter", "object")`, msgFieldAsJSON("filter", "object"))
	s.Add("msgToolList(shop)", msgToolList("shop", []source.Tool{list, cancel}))
	s.Add("msgHelp(shop, listOrders)", msgHelp("shop", list))
	s.Add("msgHelp(shop, cancelOrder)", msgHelp("shop", cancel))
	s.Add("msgSubagentUsage", msgSubagentUsage)
	s.Add("msgSubagentNoAnswer", fmt.Sprintf(msgSubagentNoAnswer, "deadline"))
	s.Add("msgSubagentStopped", fmt.Sprintf(msgSubagentStopped, "length"))
	s.Add("msgSubagentStarted", fmt.Sprintf(msgSubagentStarted, "subagent-1"))
	s.Add("msgSteerUsage", msgSteerUsage)
	s.Add("msgSteered", fmt.Sprintf(msgSteered, "subagent-1"))
	s.Add("msgStopUsage", msgStopUsage)
	s.Add("msgSubagentEnded", fmt.Sprintf(msgSubagentEnded, "subagent-1"))
	s.Check(t, "testdata/messages.golden", *update)
}
