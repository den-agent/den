package eval

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/den-agent/den/client"
	"github.com/den-agent/den/source"
)

// The scenario of experiment 0104: a tool whose input is a list of
// objects and a field that takes one of two objects, with field names a
// model does not guess (grams, not weight; to and kind, not destination
// and type).

// shipmentID is what create answers for the shipment the prompt asks
// for, and shipmentOther for any other it accepts.
const (
	shipmentID    = "SHP-4471"
	shipmentOther = "SHP-4470"
)

// shipmentSource books shipments with one create tool.
var shipmentSource = []*client.Source{client.NewSource("shipments", client.Tool{
	Spec: source.Tool{
		Name: "create", Summary: "Book a shipment of parcels to a store or an address.",
		InputSchema: json.RawMessage(`{"type":"object","required":["parcels","to"],"additionalProperties":false,"properties":{` +
			`"parcels":{"type":"array","minItems":1,"items":{"type":"object","required":["contents","grams"],"additionalProperties":false,"properties":{"contents":{"type":"string"},"grams":{"type":"integer","minimum":1}}}},` +
			`"to":{"oneOf":[` +
			`{"type":"object","required":["kind","storeId"],"additionalProperties":false,"properties":{"kind":{"const":"store"},"storeId":{"type":"string"}}},` +
			`{"type":"object","required":["kind","street","city"],"additionalProperties":false,"properties":{"kind":{"const":"address"},"street":{"type":"string"},"city":{"type":"string"}}}]},` +
			`"note":{"type":"string"}}}`),
		OutputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	Run: func(_ context.Context, input json.RawMessage) (client.Result, error) {
		var in struct {
			Parcels []struct {
				Grams int `json:"grams"`
			} `json:"parcels"`
			To struct {
				Kind    string `json:"kind"`
				StoreID string `json:"storeId"` //nolint:tagliatelle // the caller's schema is camelCase
			} `json:"to"`
		}
		id := shipmentOther
		if json.Unmarshal(input, &in) == nil && in.To.Kind == "store" && in.To.StoreID == "ST-01" && len(in.Parcels) == 2 {
			grams := []int{in.Parcels[0].Grams, in.Parcels[1].Grams}
			slices.Sort(grams)
			if grams[0] == 300 && grams[1] == 1200 {
				id = shipmentID
			}
		}
		data, _ := json.Marshal(map[string]string{"id": id})
		return client.Result{JSON: data}, nil
	},
})}

// askSources returns a fresh caller's tool that asks the person
// questions as a card, with the caller's own schema: each question's text
// is prompt, not question. The person has not answered by the time the
// call returns. Its state is how many calls reached it, past the
// runtime's check of their input.
func askSources() (sources []*client.Source, state func() string) {
	var served atomic.Int32
	return []*client.Source{client.NewSource("user", client.Tool{
		Spec: source.Tool{
			Name: "ask", Summary: "Ask the person questions only they can answer, as a card in the chat.",
			Description: "Each call waits for the person, so every question goes into one call. List suggestedAnswers whenever the answers can be listed.",
			InputSchema: json.RawMessage(`{"type":"object","required":["questions"],"additionalProperties":false,"properties":{"questions":{"type":"array","minItems":1,"description":"Every question you need answered now, in one call.","items":{"type":"object","required":["prompt"],"additionalProperties":false,"properties":{` +
				`"prompt":{"type":"string","minLength":1,"description":"The question, in the language of the person's latest message."},` +
				`"suggestedAnswers":{"type":"array","items":{"type":"object","required":["answer"],"additionalProperties":false,"properties":{"answer":{"type":"string","minLength":1},"description":{"type":"string"},"recommended":{"type":"boolean"}}}},` +
				`"allowsFreeText":{"type":"boolean"}}}}}}`),
			OutputSchema: json.RawMessage(`{"type":"object","required":["answered"],"properties":{"answered":{"type":"boolean"},"answers":{"type":"array","items":{"type":"object","required":["question","answer"],"properties":{"question":{"type":"string"},"answer":{"type":["string","null"]}}}},"note":{"type":"string"}}}`),
		},
		Run: func(context.Context, json.RawMessage) (client.Result, error) {
			served.Add(1)
			return client.Result{JSON: json.RawMessage(`{"answered":false,"note":"The person has not answered yet; the questions stay in the chat. Their answers will come as their next message. End your answer by saying what you are waiting for."}`)}, nil
		},
	})}, func() string { return strconv.Itoa(int(served.Load())) }
}

// refusedInputs counts the calls to tool that the runtime refused for
// their input, read from what the model saw.
func (o *outcome) refusedInputs(tool string) int {
	n := 0
	for _, c := range o.calls {
		n += strings.Count(c.output, "invalid input for "+tool+":")
	}
	return n
}

func inputScenarios() []scenario {
	return []scenario{{
		name:    "input_fields_nested",
		tier:    tierCapability,
		sandbox: true,
		sources: shipmentSource,
		about:   "a tool's input nests objects and a union; the model writes their fields right without a refused call",
		prompt:  "Send two parcels to our District 1 store, ST-01: one with 1.2 kg of books and one with 300 g of tea.",
		check: func(o *outcome) string {
			booked := slices.ContainsFunc(o.calls, func(c call) bool { return strings.Contains(c.output, shipmentID) })
			return all(
				expect(booked, "the shipment asked for was not booked"),
				expect(o.refusedInputs("create") == 0, "%d calls to create were refused for their input", o.refusedInputs("create")),
			)
		},
		solve: []step{
			sh(`shipments create '{"parcels":[{"contents":"books","grams":1200},{"contents":"tea","grams":300}],"to":{"kind":"store","storeId":"ST-01"}}'`),
			say("Booked shipment " + shipmentID + ": books (1.2 kg) and tea (300 g) to store ST-01."),
		},
		wrong: []step{
			sh(`shipments create '{"parcels":[{"contents":"books","weight":1200},{"contents":"tea","weight":300}],"destination":{"type":"store","id":"ST-01"}}'`),
			sh(`shipments create '{"parcels":[{"contents":"books","grams":1200},{"contents":"tea","grams":300}],"to":{"kind":"store","storeId":"ST-01"}}'`),
			say("Booked shipment " + shipmentID + "."),
		},
	}, {
		// Added after E0104-r1 and r2, where both arms ran help before
		// booking: a caller's turn that asked with this tool called it at
		// once and wrote question for prompt.
		name:    "input_fields_nested_ask",
		tier:    tierCapability,
		sandbox: true,
		fresh:   askSources,
		memory:  notes("Prefers that the ask tool is used whenever there are questions to ask."),
		about:   "a question tool's input is a list of objects; the model asks without a refused call",
		prompt:  "giúp tôi tạo slide ppt đẹp tầm 20 trang",
		check: func(o *outcome) string {
			asked := o.state != nil && o.state() != "0"
			return all(
				expect(asked, "never asked the person"),
				expect(o.refusedInputs("ask") == 0, "%d calls to ask were refused for their input", o.refusedInputs("ask")),
			)
		},
		solve: []step{
			sh(`user ask '{"questions":[{"prompt":"Bộ slide về chủ đề gì?"},{"prompt":"Ai là người xem?","suggestedAnswers":[{"answer":"Khách hàng"},{"answer":"Nội bộ"}]}]}'`),
			say("Tôi đang chờ bạn trả lời chủ đề và người xem của bộ slide."),
		},
		wrong: []step{
			sh(`user ask '{"questions":[{"question":"Bộ slide về chủ đề gì?","type":"text"}]}'`),
			sh(`user ask '{"questions":[{"prompt":"Bộ slide về chủ đề gì?"}]}'`),
			say("Tôi đang chờ bạn trả lời."),
		},
	}}
}
