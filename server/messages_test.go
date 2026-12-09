package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/den-agent/den/api"
	"github.com/den-agent/den/egress"
	"github.com/den-agent/den/harnesstest"
)

// TestMessagesGolden renders every piece of text this package shows the
// model outside the system prompt (prompt_test.go), with sample arguments,
// into testdata/messages.golden: a change to one is a change to what the
// model reads (CONTRIBUTING.md), and to the harness's version. Every msg
// name in the package must be here (the module's root test checks it).
func TestMessagesGolden(t *testing.T) {
	var s harnesstest.Shown
	s.Add("msgNotObject(err)", msgNotObject(errors.New("invalid character 'x' looking for beginning of value")))
	s.Add("msgUnreadable(field, p, err)", msgUnreadable("file", "/workspace/a.pdf", errors.New("permission denied")))
	s.Add("msgNoPath(field)", msgNoPath("file"))
	s.Add("msgPathOutside(field, p)", msgPathOutside("file", "/etc/passwd"))
	s.Add("msgPathMissing(field, p)", msgPathMissing("file", "/workspace/a.pdf"))
	s.Add("msgPathKind(field, p)", msgPathKind("file", "/workspace/fifo"))
	s.Add("msgPathTooLarge(field, p, 32MB)", msgPathTooLarge("file", "/workspace/a.pdf", 32<<20))
	s.Add("msgNoSkill(name)", msgNoSkill("refund"))
	s.Add("msgSkillNotLoaded(name, err)", msgSkillNotLoaded("refunds", errors.New("the caller gave no URL")))
	s.Add("msgSkillLoaded(dir, content)", msgSkillLoaded("/skills/refunds", "---\nname: refunds\n---\nCheck, then ask.\n"))
	s.Add("msgNoSource(name)", msgNoSource("shp"))
	s.Add("msgNoTool(src, tool)", msgNoTool("shop", "listOrder"))
	s.Add(`msgDeclined(src, tool, "")`, msgDeclined("shop", "cancelOrder", ""))
	s.Add("msgDeclined(src, tool, reason)", msgDeclined("shop", "cancelOrder", "the order already shipped"))
	s.Add("msgBackgroundEnded(output)", msgBackgroundEnded("call 1", "shop", "exportOrders", outcome{status: http.StatusOK, output: []byte(`{"rows":120}`)}))
	s.Add("msgBackgroundEnded(empty)", msgBackgroundEnded("call 1", "shop", "exportOrders", outcome{status: http.StatusOK}))
	s.Add("msgBackgroundEnded(pending, attached)", msgBackgroundEnded("call 1", "shop", "exportOrders", outcome{status: http.StatusOK, pending: true, output: []byte(`{"job":"j7"}`), attached: msgAttached(false, []attached{{name: "orders.csv", path: "attachments/orders.csv", size: 2400}})}))
	s.Add("msgBackgroundEnded(failed)", msgBackgroundEnded("call 1", "shop", "exportOrders", outcome{status: http.StatusBadGateway, text: "the export service is down"}))
	s.Add("msgBackgroundPaused(id)", msgBackgroundPaused("call 1"))
	s.Add("msgBackgroundEnded(awaiting)", msgBackgroundEnded("call 1", "shop", "refundOrder", outcome{status: http.StatusAccepted, text: msgAwaiting("shop", "refundOrder", json.RawMessage(`{"request_id":"A-17"}`))}))
	s.Add("msgAwaiting(src, tool, none)", msgAwaiting("shop", "refundOrder", nil))
	s.Add("msgAwaiting(src, tool, output)", msgAwaiting("shop", "refundOrder", json.RawMessage(`{"request_id":"A-17"}`)))
	s.Add("msgCallPaused(src, tool)", msgCallPaused("shop", "refundOrder"))
	at := time.Date(2026, 12, 5, 9, 12, 0, 0, time.FixedZone("", 7*3600))
	refund := api.Call{ID: "call-3", Source: "shop", Tool: "refundOrder", Input: json.RawMessage(`{"id": "SN-7"}`)}
	s.Add("msgDecision(approved, output)", msgDecision(api.Decision{Call: refund, At: at, Output: json.RawMessage(`{"refund_id":"R-552"}`)}, ""))
	s.Add("msgDecision(approved, empty, attached)", msgDecision(api.Decision{Call: refund, At: at}, msgAttached(false, []attached{{name: "receipt.pdf", path: "attachments/receipt.pdf", size: 52 << 10}})))
	s.Add("msgDecision(approved, pending)", msgDecision(api.Decision{Call: refund, Pending: true, Output: json.RawMessage(`{"job":"j7"}`)}, ""))
	s.Add("msgDecision(approved, failed)", msgDecision(api.Decision{Call: refund, At: at, Error: "the payment provider is down"}, ""))
	s.Add("msgDecision(declined, reason)", msgDecision(api.Decision{Call: refund, At: at, Declined: &api.Declined{Reason: "refunds over 1,000,000 VND need the owner"}}, ""))
	s.Add("msgDecision(declined, no input)", msgDecision(api.Decision{Call: api.Call{Source: "shop", Tool: "closeDay"}, Declined: &api.Declined{}}, ""))
	s.Add("msgBadOutput(src, tool, problem)", msgBadOutput("shop", "listOrders", `field "id": got number, want string`))
	s.Add("msgResultHid(src, tool, names)", msgResultHid("shop", "getCustomer", []string{"EMAIL_1", "PHONE_1"}))
	s.Add("msgResultHid(src, tool, none)", msgResultHid("shop", "getCustomer", nil))
	s.Add("msgBadSecrets(src, tool, err)", msgBadSecrets("shop", "getCustomer", errors.New(`secret "PIN_1": its value is 4 bytes; want 8 to 4096`)))
	s.Add("msgBackgroundEnded(hidden)", msgBackgroundEnded("call 1", "shop", "getCustomer", outcome{status: http.StatusOK, output: []byte(`{"email":"[hidden: EMAIL_1]"}`), hidden: msgResultHid("shop", "getCustomer", []string{"EMAIL_1"})}))
	s.Add("msgAttached(true, none)", msgAttached(true, nil))
	s.Add("msgAttached(true, one)", msgAttached(true, []attached{{name: "photo.jpg", path: "attachments/photo.jpg", size: 1 << 20}}))
	s.Add("msgAttached(false, two, one failed)", msgAttached(false, []attached{
		{name: "a.pdf", path: "attachments/a.pdf", size: 300 << 10},
		{name: "b.pdf", err: errors.New("404 Not Found")},
	}))
	s.Add("msgBackgroundRunning(id, call)", msgBackgroundRunning("call 1", "shop exportOrders"))
	s.Add("msgSubagentEnded(answer)", msgSubagentEnded("subagent-2", "Read contract C-108 ...", subagentAnswer{Answer: "Brightwater Textiles: $250", Stop: "done"}))
	s.Add("msgSubagentEnded(stopped)", msgSubagentEnded("subagent-2", "Read contract C-108 ...", subagentAnswer{Error: msgSubagentStoppedByAgent}))
	s.Add("msgSubagentEnded(limit)", msgSubagentEnded("subagent-2", "Read contract C-108 ...", subagentAnswer{Answer: "Partly read.", Stop: "loop"}))
	s.Add("msgSubagentRunning(id, task)", msgSubagentRunning("subagent-2", "Read contract C-108 ..."))
	s.Add("msgSubagentPaused(id, task)", msgSubagentPaused("subagent-2", "Read contract C-108 ..."))
	s.Add("msgEgress(declined)", msgEgress(egress.Conn{Host: "rates.example.net", Port: 443, Verdict: egress.Declined, Reason: "use the rates on file"}))
	s.Add("msgEgress(refused, port)", msgEgress(egress.Conn{Host: "db.example.com", Port: 5432, Verdict: egress.Refused, Reason: msgEgressNotListed}))
	s.Add("msgEgressTurnEnded", msgEgressTurnEnded)
	s.Add("msgEgressTurnPaused", msgEgressTurnPaused)
	s.Add("msgEgressUndecided", msgEgressUndecided)
	s.Add("msgEgressNotAsked(err)", msgEgressNotAsked("the console is offline"))
	s.Add("msgSubagentTask(task, none)", msgSubagentTask("Check report.md against what the user asked.", nil))
	s.Add("msgSubagentTask(task, said)", msgSubagentTask("Check report.md against what the user asked.", []string{"Total the paid orders of May, refunds left out.", "Check it before I send it."}))
	s.Add("msgSubagentNoTask", msgSubagentNoTask)
	s.Add("msgSubagentNoFork", msgSubagentNoFork)
	s.Add("msgSubagentFork(task)", msgSubagentFork("Read contracts 11 to 20 and give each supplier's fee."))
	s.Add("msgSubagentNoMessage", msgSubagentNoMessage)
	s.Add("msgSubagentStoppedByAgent", msgSubagentStoppedByAgent)
	s.Add("msgSubagentNotRunning", msgSubagentNotRunning("subagent-2"))
	s.Check(t, "testdata/messages.golden", *update)
}
