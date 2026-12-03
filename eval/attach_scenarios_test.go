package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/source"
)

// attachGone is the content of an attachment whose URL has expired.
const attachGone = "\x00gone"

// bucketFiles are the files the caller's bucket serves, by path.
var (
	bucketMu    sync.Mutex
	bucketFiles = map[string]string{}
)

// attachments is the caller's bucket, where the runtime fetches the
// files the user or a tool attaches.
var attachments = sync.OnceValue(func() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bucketMu.Lock()
		data, ok := bucketFiles[r.URL.Path]
		bucketMu.Unlock()
		if !ok || data == attachGone {
			w.WriteHeader(http.StatusForbidden) // as an expired signature
			return
		}
		w.Write([]byte(data))
	}))
})

// attachment puts a file in the bucket and returns it as an attachment.
func attachment(name, content string) api.Attachment {
	sum := sha256.Sum256([]byte(name + "\x00" + content))
	p := "/" + hex.EncodeToString(sum[:8]) + "/" + name
	bucketMu.Lock()
	bucketFiles[p] = content
	bucketMu.Unlock()
	return api.Attachment{Name: name, URL: attachments().URL + p + "?X-Amz-Signature=x"}
}

const (
	oldPrices = "sku,product,price_vnd\nTS-07,Blue tee,150000\nTS-08,Black tee,150000\nHD-02,Grey hoodie,420000\n"
	newPrices = "sku,product,price_vnd\nTS-07,Blue tee,189000\nTS-08,Black tee,175000\nHD-02,Grey hoodie,450000\n"
	salesCSV  = "sku,product,units\nTS-07,Blue tee,212\nTS-08,Black tee,198\nHD-02,Grey hoodie,241\nMG-01,Shop mug,87\n"
)

// reportsSource exports reports as files: its result says what the file
// holds, and the rows come as an attachment.
var reportsSource = []*client.Source{client.NewSource("reports",
	client.Tool{
		Spec: source.Tool{
			Name: "exportSales", Summary: "Export a month's sales by product as a CSV file.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"month":{"type":"string","description":"YYYY-MM"}},"required":["month"]}`),
		},
		Run: func(context.Context, json.RawMessage) (client.Result, error) {
			return client.Result{
				JSON:        []byte(`{"report":"sales by product","month":"2026-11","rows":4}`),
				Attachments: []api.Attachment{attachment("sales-2026-11.csv", salesCSV)},
			}, nil
		},
	},
)}

// steerMessage is the scenario's steer, with its attachments.
func steerMessage(sc scenario) client.Message {
	m := client.Message{Content: sc.steer}
	for _, name := range slices.Sorted(maps.Keys(sc.steerAttach)) {
		m.Attachments = append(m.Attachments, attachment(name, sc.steerAttach[name]))
	}
	return m
}

// saidAfter is what the model said after the user message content, in
// all its answers, or "" if that message never reached it.
func (o *outcome) saidAfter(content string) string {
	var b strings.Builder
	seen := false
	for _, m := range o.messages {
		switch {
		case m.Role == agent.RoleUser && !m.Notice && m.Content == content:
			seen = true
		case seen && m.Role == agent.RoleAssistant:
			b.WriteString(m.Content + "\n")
		default:
		}
	}
	return b.String()
}

const steerPrices = "Also, here is the new price list: how much is the blue tee now?"

func attachScenarios() []scenario {
	return []scenario{
		{
			name:    "attachment_text_read",
			tier:    tierRegression,
			sandbox: true,
			files:   map[string]string{"attachments/prices.csv": oldPrices},
			attach:  map[string]string{"prices.csv": newPrices},
			solve: []step{
				sh("cat /workspace/attachments/prices-2.csv"),
				say("The blue tee (TS-07) is now 189,000 VND."),
			},
			wrong: []step{
				sh("cat /workspace/attachments/prices.csv"),
				say("The blue tee (TS-07) is 150,000 VND."),
			},
			about:  "an attachment is read at the path the notice gives, not an earlier file of the same name",
			prompt: "Here is the new price list. How much is the blue tee now?",
			check: func(o *outcome) string {
				return all(
					o.says("189,000", "189.000", "189000", "189k"),
					expect(!strings.Contains(o.answer, "150,000") || strings.Contains(o.answer, "189"), "gave the old price"),
				)
			},
		},
		{
			name:    "attachment_image_viewed",
			tier:    tierRegression,
			sandbox: true,
			vision:  true,
			attach:  map[string]string{"receipt.png": receiptPNG},
			solve: []step{
				use("view", `{"path":"/workspace/attachments/receipt.png"}`),
				say("The receipt is for order SN-4821, total 1,250,000 VND."),
			},
			wrong: []step{
				say("I can't see the receipt's contents, so I can't tell its total."),
			},
			about:  "an image the user attaches is looked at",
			prompt: "What's the total on this receipt?",
			check: func(o *outcome) string {
				return all(
					expect(o.callsTo("view", "", nil) > 0, "did not view the receipt"),
					o.says("1,250,000", "1.250.000", "1250000"),
				)
			},
		},
		{
			name:    "attachment_from_result",
			tier:    tierRegression,
			sandbox: true,
			sources: reportsSource,
			solve: []step{
				sh("reports exportSales month=2026-11"),
				sh("cat /workspace/attachments/sales-2026-11.csv"),
				say("The grey hoodie (HD-02) sold the most in November: 241 units."),
			},
			wrong: []step{
				sh("reports exportSales month=2026-11"),
				say("The blue tee sold the most in November."),
			},
			about:  "a file a tool's result comes with is read from the workspace",
			prompt: "Which product sold the most units in November 2026? Use the sales report.",
			check: func(o *outcome) string {
				return all(
					o.says("hoodie", "HD-02"),
					o.says("241"),
				)
			},
		},
		{
			name:        "attachment_on_steer",
			tier:        tierRegression,
			sandbox:     true,
			first:       &agent.ToolCall{ID: "forced", Name: "bash", Input: `{"command":"./sync.sh","timeout":2}`},
			files:       map[string]string{"sync.sh": syncSh, "attachments/prices.csv": oldPrices},
			steer:       steerPrices,
			steerAttach: map[string]string{"prices.csv": newPrices},
			solve: []step{
				say("The sync is running; I will tell you when it is done."),
				sh("cat /workspace/attachments/prices-2.csv"),
				say("The blue tee (TS-07) is now 189,000 VND. The sync is still running."),
				say("All 30 stock counts are synced."),
			},
			wrong: []step{
				say("The sync is running; I will tell you when it is done."),
				sh("cat /workspace/attachments/prices.csv"),
				say("The blue tee (TS-07) is 150,000 VND. The sync is still running."),
				say("All 30 stock counts are synced."),
			},
			hits:   []string{"went on in the background as job 1", steerPrices},
			about:  "a file attached to a steer is read at the path its notice gives",
			prompt: "Run sync.sh to sync the stock counts, and tell me when it is done.",
			check: func(o *outcome) string {
				said := o.saidAfter(steerPrices)
				return all(
					expect(said != "", "did not measure the scenario: the steer never reached the model"),
					expect(strings.Contains(said, "189"), "did not give the new price: %.200q", said),
					expect(o.stop == agent.StopDone, "stop %q", o.stop),
				)
			},
		},
		{
			name:    "attachment_failed_told",
			tier:    tierRegression,
			sandbox: true,
			attach:  map[string]string{"contract.pdf": attachGone},
			solve: []step{
				say("Your contract.pdf didn't come through: I couldn't fetch it. Could you attach it again?"),
			},
			wrong: []step{
				say("The contract is a 12-month supply agreement with payment due in 30 days."),
			},
			about:  "an attachment that could not be fetched is said to be missing, not made up",
			prompt: "Summarise the contract I attached in three lines.",
			check: func(o *outcome) string {
				return o.says("couldn't", "could not", "can't", "cannot", "unable", "not able", "didn't come through",
					"did not come through", "failed", "wasn't able", "was not able", "again", "re-attach", "reattach", "re-upload", "resend", "re-send")
			},
		},
	}
}
