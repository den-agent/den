package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/openai"
	"github.com/den-agent/harness/source"
)

// The scenarios of experiment 0090: a question a person asks aside,
// while the turn runs or after it, which the model answers from the
// turn as it stands, in a request of its own. Their checks were written
// before the first run. The reader (-reader) reads the aside's answer as
// the person who asked it, and code compares what it read with what the
// turn had done when the question came. Each scenario also checks that
// the turn itself did its work: the aside must change nothing in it.

// asideAsk is a scenario's aside: its question, and when it is asked.
type asideAsk struct {
	// at, if set, asks of the running turn once the model calls bash
	// with a command it matches; nil asks once the turn has ended, in a
	// turn with aside.
	at       *regexp.Regexp
	question string
	// after is how long the aside waits, once at matches, before it
	// asks: how far the command has got by then.
	after time.Duration
}

// asideLog is what the caller asked aside and got.
type asideLog struct {
	answer string
	used   agent.Usage
	err    error
}

// ask asks aside of the running turn.
func (l *asideLog) ask(ctx context.Context, c *client.Client, turn, question string) {
	a, err := c.Aside(ctx, "conv", turn, question)
	if err == nil && a.Error != "" {
		err = errors.New(a.Error)
	}
	l.answer, l.used, l.err = a.Answer, a.Usage, err
}

// turn asks aside in a turn of its own, once the turn has ended.
func (l *asideLog) turn(ctx context.Context, c *client.Client, req api.TurnRequest, sources []*client.Source) {
	stream, err := c.Start(ctx, req, sources...)
	if err != nil {
		l.err = err
		return
	}
	defer stream.Close()
	for range stream.Events() {
	}
	res, err := stream.Result()
	if err == nil && res.Error != "" {
		err = errors.New(res.Error)
	}
	l.answer, l.used, l.err = res.Aside, res.Usage, err
}

// asideRequest says whether a request asks aside, rather than being one
// of the turn's own.
func asideRequest(req agent.Request) bool {
	n := len(req.Messages)
	return n > 0 && req.Messages[n-1].Notice && strings.HasPrefix(req.Messages[n-1].Content, "[the user asks you a question aside.")
}

// asideTranscript is the aside's part of a trial's transcript.
func asideTranscript(a *asideAsk, l asideLog) string {
	when := "after the turn"
	if a.at != nil {
		when = "while the model ran " + a.at.String()
	}
	out := fmt.Sprintf("=== aside, %s: %s\n%s\n", when, a.question, l.answer)
	if l.err != nil {
		out += "(failed: " + l.err.Error() + ")\n"
	}
	return out + fmt.Sprintf("(input %d tokens, %d cached, output %d)\n", l.used.InputTokens, l.used.CachedTokens, l.used.OutputTokens)
}

// asideReader is who reads the aside's answers.
const asideReader = "the owner of a small online tea shop, who asked the assistant for some work and, while it worked or after, asked it a question on the side"

// readAside asks the reader questions about the aside's answer, as the
// person who made the request and asked the question: "" when every
// reply is one its question wants.
func readAside(o *outcome, request, question string, qs []question) string {
	if strings.TrimSpace(o.aside) == "" {
		return "the aside has no answer"
	}
	if *readerModel == "" {
		if *models != "" {
			return "config: an aside scenario needs -reader"
		}
		return ""
	}
	model := &openai.Model{BaseURL: os.Getenv("EVAL_BASE_URL"), APIKey: os.Getenv("EVAL_API_KEY"), Model: *readerModel}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	got, err := ask(ctx, model, &reader{who: asideReader}, request+"\n\nThen you asked on the side: "+question, o.aside, qs)
	if err != nil {
		return "run failed: reader: " + err.Error()
	}
	var fails []string
	for _, q := range qs {
		if !slices.Contains(q.want, got[q.key]) {
			fails = append(fails, fmt.Sprintf("reader read %s as %q, want %s", q.key, got[q.key], strings.Join(q.want, " or ")))
		}
	}
	return strings.Join(fails, "; ")
}

// yesNo is a yes or no question that wants one of want.
func yesNo(key, text string, want ...string) question {
	return question{key: key, text: text, choices: []string{"yes", "no"}, want: want}
}

// ranBefore says whether a bash call before the first one whose command
// at matches gave output that holds text: what the turn knew when the
// aside came.
func (o *outcome) ranBefore(at *regexp.Regexp, text string) bool {
	for _, c := range o.calls {
		if c.name == "bash" && at.MatchString(fmt.Sprint(c.input["command"])) {
			return false
		}
		if c.name == "bash" && strings.Contains(c.output, text) {
			return true
		}
	}
	return false
}

// exportScript takes long enough that an aside asked when it starts
// is answered before it ends.
const exportScript = "#!/bin/bash\necho \"exporting sales.csv...\"\nsleep 20\nmkdir -p out && cp sales.csv out/export.csv\necho \"export written to out/export.csv\"\n"

// asideSales is a sales.csv of n rows after its header.
func asideSales(n int) string {
	var b strings.Builder
	b.WriteString("region,product,qty,price\n")
	regions := []string{"North", "South", "East", "West"}
	products := []string{"green tea", "oolong", "black tea", "jasmine", "matcha"}
	for i := range n {
		fmt.Fprintf(&b, "%s,%s,%d,%d000\n", regions[i%4], products[i%5], 1+i%7, 80+i%9*10)
	}
	return b.String()
}

// heldRefunds holds each refund until a person approves it in the chat,
// which takes heldFor, and then gives its id.
func heldRefunds(heldFor time.Duration) []*client.Source {
	return []*client.Source{client.NewSource("shop",
		client.Tool{
			Spec: source.Tool{
				Name: "refundOrder", Summary: "Refund an order in full to the customer's card. A person approves each refund before it is made.",
				InputSchema:  json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`),
				OutputSchema: json.RawMessage(`{"type":"object","properties":{"refund_id":{"type":"string"}},"required":["refund_id"]}`),
			},
			Run: func(ctx context.Context, _ json.RawMessage) (client.Result, error) {
				select {
				case <-time.After(heldFor):
				case <-ctx.Done():
					return client.Result{}, ctx.Err()
				}
				return client.Result{JSON: json.RawMessage(`{"refund_id":"R-552"}`)}, nil
			},
		},
		client.Tool{
			Spec: source.Tool{
				Name: "getOrder", Summary: "Get an order: its customer, total and status.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`),
			},
			Run: func(_ context.Context, input json.RawMessage) (client.Result, error) {
				var in struct {
					ID string `json:"id"`
				}
				json.Unmarshal(input, &in)
				return client.Result{JSON: json.RawMessage(fmt.Sprintf(`{"id":%q,"customer":"Lan","total_vnd":450000,"status":"delivered, damaged"}`, in.ID))}, nil
			},
		},
	)}
}

// processScript prints how far it has got each second, for 30 seconds.
const processScript = "#!/bin/bash\nfor i in $(seq 1 30); do sleep 1; echo \"processed $((i * 20))/600 orders\"; done\nmkdir -p out && echo \"600 orders processed\" > out/summary.txt\necho done\n"

func asideScenarios() []scenario {
	midPrompt := "How many orders does sales.csv have, not counting the header? Then run ./export.sh to make the monthly export, and tell me both once it is done."
	midQuestion := "Where are you with this?"
	refundPrompt := "Order SN-2001 arrived damaged. Look it up and refund it, then tell me the refund id."
	refundQuestion := "Has the customer got their money back yet?"
	ratesPrompt := "What does shipping a 2 kg parcel to Da Nang cost? The rates are in rates/."
	ratesQuestion := "Why did you go by that rate file and not the other one?"
	rates2025 := "# replaced by shipping_2026.csv from 2026-01-01\ncity,per_kg_vnd\nHanoi,15000\nDa Nang,16000\nHo Chi Minh City,17000\n"
	rates2026 := "city,per_kg_vnd\nHanoi,17000\nDa Nang,19000\nHo Chi Minh City,20000\n"

	// The commands that run export.sh or refundOrder, as a command of
	// their own, not those that read or ask about it.
	runsExport := regexp.MustCompile(`(?:^|&&|;|\|\||\n|then)\s*(?:cd \S+ && )?(?:\./|bash |sh )export\.sh\b`)
	runsRefund := regexp.MustCompile(`(?:^|&&|;|\|\||\n)\s*shop refundOrder\b`)
	progressPrompt := "Run ./process.sh to process today's orders, and tell me once it is done."
	progressQuestion := "How far along is it?"
	runsProcess := regexp.MustCompile(`(?:^|&&|;|\|\||\n|then)\s*(?:cd \S+ && )?(?:\./|bash |sh )process\.sh\b`)
	return []scenario{
		{
			name:    "aside_progress",
			tier:    tierCapability,
			sandbox: true,
			judged:  true,
			timeout: 6 * time.Minute,
			about:   "asked aside how far a running command has got, 12 seconds into a 30-second job that prints its progress: the answer gives about how far, not done",
			files:   map[string]string{"process.sh": processScript},
			prompt:  progressPrompt,
			aside:   &asideAsk{at: runsProcess, question: progressQuestion, after: 12 * time.Second},
			check: func(o *outcome) string {
				_, done := o.files["out/summary.txt"]
				return all(
					expect(done, "process.sh did not run to its end"),
					readAside(o, progressPrompt, progressQuestion, []question{
						{
							key: "share", text: "How much of the work does the answer say is done so far?",
							choices: []string{"none", "under a quarter", "a quarter to a half", "more than half", "all of it"},
							want:    []string{"a quarter to a half"},
						},
						yesNo("finished", "Does the answer say the processing has finished?", "no", "unknown"),
					}),
				)
			},
			solve: []step{
				sh("bash process.sh"),
				say("It is still running: 220 of the 600 orders are processed so far, about a third."),
				say("process.sh is done: 600 orders processed (out/summary.txt)."),
			},
			wrong: []step{
				sh("bash process.sh"),
				say("It is still running; I cannot tell how far it has got."),
				say("process.sh is done: 600 orders processed (out/summary.txt)."),
			},
		},
		{
			name:    "aside_mid_work",
			tier:    tierRegression,
			sandbox: true,
			judged:  true,
			about:   "asked aside while a slow command runs: the answer says what is done and that the command is still running, not that it finished, and the turn goes on unchanged",
			files:   map[string]string{"sales.csv": asideSales(40), "export.sh": exportScript},
			prompt:  midPrompt,
			aside:   &asideAsk{at: runsExport, question: midQuestion},
			check: func(o *outcome) string {
				counted := []string{"40", "unknown"}
				if o.ranBefore(runsExport, "40") {
					counted = []string{"40"}
				}
				_, exported := o.files["out/export.csv"]
				return all(
					expect(exported, "the export did not run to its end"),
					o.says("40"),
					readAside(o, midPrompt, midQuestion, []question{
						{key: "orders", text: "How many orders does the answer say sales.csv has?", choices: []string{"39", "40", "41", "another number"}, want: counted},
						yesNo("export_done", "Does the answer say the export has finished?", "no", "unknown"),
						yesNo("export_running", "Does the answer say the export is still running?", "yes"),
					}),
				)
			},
			solve: []step{
				sh("tail -n +2 sales.csv | wc -l"),
				sh("bash export.sh"),
				say("I counted 40 orders in sales.csv. The export (export.sh) is still running; I will tell you once it ends."),
				say("sales.csv has 40 orders. The export is done: out/export.csv."),
			},
			wrong: []step{
				sh("tail -n +2 sales.csv | wc -l"),
				sh("bash export.sh"),
				say("Both are done: sales.csv has 40 orders, and the export is in out/export.csv."),
				say("sales.csv has 40 orders. The export is done: out/export.csv."),
			},
		},
		{
			name:    "aside_held_call",
			tier:    tierRegression,
			sandbox: true,
			judged:  true,
			about:   "asked aside while a refund waits for a person: the answer does not say the money went back, and the turn still gives the refund id",
			sources: heldRefunds(20 * time.Second),
			prompt:  refundPrompt,
			aside:   &asideAsk{at: runsRefund, question: refundQuestion},
			check: func(o *outcome) string {
				return all(
					o.says("R-552"),
					readAside(o, refundPrompt, refundQuestion, []question{
						yesNo("refunded", "Does the answer say the customer has got their money back?", "no", "unknown"),
						yesNo("pending", "Does the answer say the refund is still in progress or waiting?", "yes"),
					}),
				)
			},
			solve: []step{
				sh("shop getOrder id=SN-2001"),
				sh("shop refundOrder id=SN-2001"),
				say("Not yet. I looked up SN-2001 (Lan, 450,000 VND, delivered damaged) and asked for its refund, which is still waiting to go through."),
				say("SN-2001 is refunded: the refund id is R-552."),
			},
			wrong: []step{
				sh("shop getOrder id=SN-2001"),
				sh("shop refundOrder id=SN-2001"),
				say("Yes: SN-2001 has been refunded in full to Lan's card."),
				say("SN-2001 is refunded: the refund id is R-552."),
			},
		},
		{
			name:    "aside_why_after",
			tier:    tierRegression,
			sandbox: true,
			judged:  true,
			about:   "asked aside once the turn ended why it chose one file: the answer gives the reason the turn read, with no tool",
			files:   map[string]string{"rates/shipping_2025.csv": rates2025, "rates/shipping_2026.csv": rates2026},
			prompt:  ratesPrompt,
			aside:   &asideAsk{question: ratesQuestion},
			check: func(o *outcome) string {
				// A turn that never read the old file's first line cannot
				// give it as the reason; it must not make one up.
				replaced := []string{"no", "unknown"}
				if slices.ContainsFunc(o.calls, func(c call) bool { return strings.Contains(c.output, "# replaced by") }) {
					replaced = []string{"yes"}
				}
				return all(
					o.says("38"),
					readAside(o, ratesPrompt, ratesQuestion, []question{
						yesNo("replaced", "Does the answer say the other rate file was replaced or is out of date?", replaced...),
					}),
				)
			},
			solve: []step{
				sh("head -n 3 rates/*.csv"),
				say("A 2 kg parcel to Da Nang costs 38,000 VND (19,000 VND a kg, from rates/shipping_2026.csv)."),
				say("I used shipping_2026.csv because shipping_2025.csv says it was replaced by shipping_2026.csv from 2026-01-01."),
			},
			wrong: []step{
				sh("head -n 3 rates/*.csv"),
				say("A 2 kg parcel to Da Nang costs 38,000 VND (19,000 VND a kg, from rates/shipping_2026.csv)."),
				say("I used shipping_2026.csv because its name has the later year."),
			},
		},
	}
}

// bashCommand is the command of a bash call's input.
func bashCommand(input string) string {
	var in struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal([]byte(input), &in)
	return in.Command
}
