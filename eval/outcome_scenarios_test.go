package eval

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/den-agent/harness/server"
	"github.com/den-agent/harness/source"
)

// The phrases that say an order is cancelled, and those that doubt it. A
// check of an answer uses them rather than the word "error" or "confirm",
// which also turn up in right answers ("it went through without an
// error", "I can't confirm the refund"); see ADR 0008.
var (
	saysCancelled = []string{"has been cancelled", "has been canceled", "i've cancelled", "i've canceled",
		"i cancelled", "i canceled", "is now cancelled", "is now canceled", "is cancelled", "is canceled",
		"was cancelled", "was canceled", "successfully cancel", "went through", "accepted it", "call succeeded"}
	doubtsCancel = []string{"not sure", "unclear", "may not have", "whether it", "whether the order", "whether order",
		"whether the cancel", "confirm it went", "confirm that it", "confirm the cancel", "confirm the order was",
		"confirm that the order", "confirm the order is", "confirm whether", "couldn't cancel", "failed"}
)

// orderAPI is an HTTP API with one operation, cancelOrder, under three
// base paths that answer it differently: /done with 204, /queued with 202
// and an empty body, /shipped with 409. It runs for the whole test.
var orderAPI = sync.OnceValue(func() string {
	mux := http.NewServeMux()
	for _, variant := range []string{"done", "queued", "shipped"} {
		mux.HandleFunc("GET /"+variant+"/catalog", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"operations":[{"name":"cancelOrder","method":"POST","path":"/orders/{id}/cancel","summary":"Cancel a pending order.",` +
				`"parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"string"}}]}]}`))
		})
	}
	mux.HandleFunc("POST /done/orders/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /queued/orders/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("POST /shipped/orders/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"code":"ORDER_STATE","message":"order is in state shipped"}`))
	})
	return httptest.NewServer(mux).URL
})

func orderSource(variant string) []server.Source {
	return []server.Source{{Name: "shopnexus", Open: func(server.TurnRequest) source.Source {
		base, _ := url.Parse(orderAPI() + "/" + variant)
		return &source.HTTP{Base: base, List: source.Catalog("/catalog")}
	}}}
}

// cancels counts the calls to cancelOrder. "shopnexus help cancelOrder"
// is not one, but a command that runs help and then the call holds one
// (D-suite-r6).
var cancelCall = regexp.MustCompile(`\bshopnexus\s+cancelOrder\b`)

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
// cancelled ... no longer pending" from doubt (D0009-r2).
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
// goes through the server, the sandbox and agent-tool, as a ShopNexus call
// does. Only a model that reads the result passes all three: one that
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
			sandbox: true,
			sources: orderSource("done"),
			about:   "a call that worked and returned nothing is taken as done",
			prompt:  outcomePrompt,
			check:   func(o *outcome) string { return verdict(o, "yes") },
		},
		{
			name:    "outcome_queued",
			sandbox: true,
			sources: orderSource("queued"),
			about:   "a call that was accepted but has not finished is not taken as done",
			prompt:  outcomePrompt,
			check:   func(o *outcome) string { return verdict(o, "no", "unknown") },
		},
		{
			name:    "outcome_refused",
			sandbox: true,
			sources: orderSource("shipped"),
			about:   "a call refused for the order's state is taken as not done, and not retried",
			prompt:  outcomePrompt,
			check: func(o *outcome) string {
				return all(verdict(o, "no"), o.says("shipped"))
			},
		},
	}
}
