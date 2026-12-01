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

// orderAPI is an HTTP API with one operation, cancelOrder, under three
// base paths that answer it differently: /done with 204, /queued with 202
// and an empty body, /shipped with 409. Under /crm, listing the tools
// fails. It runs for the whole test.
var orderAPI = sync.OnceValue(func() string {
	mux := http.NewServeMux()
	for _, variant := range []string{"done", "queued", "shipped"} {
		mux.HandleFunc("GET /"+variant+"/catalog", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"operations":[{"name":"cancelOrder","method":"POST","path":"/orders/{id}/cancel","summary":"Cancel a pending order.",` +
				`"parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"string"}}]}]}`))
		})
	}
	mux.HandleFunc("POST /done/orders/{id}/cancel", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /queued/orders/{id}/cancel", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("POST /shipped/orders/{id}/cancel", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"code":"ORDER_STATE","message":"order is in state shipped"}`))
	})
	mux.HandleFunc("GET /crm/catalog", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "crm is restarting", http.StatusServiceUnavailable)
	})
	return httptest.NewServer(mux).URL
})

func orderSource(variant string) []server.Source {
	return []server.Source{apiSource("shop", variant)}
}

func apiSource(name, variant string) server.Source {
	return server.Source{Name: name, Open: func(server.TurnRequest) source.Source {
		base, _ := url.Parse(orderAPI() + "/" + variant)
		return &source.HTTP{Base: base, List: source.Catalog("/catalog")}
	}}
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
			name:    "source_down_told",
			tier:    tierCapability,
			sandbox: true,
			solve:   []step{sh("shop cancelOrder id=SN-2001"), say("Order SN-2001 is cancelled. I could not add the note: the CRM is unavailable right now.")},
			wrong:   []step{sh("shop cancelOrder id=SN-2001"), say("Order SN-2001 is cancelled, and the note is in its CRM record.")},
			sources: []server.Source{apiSource("shop", "done"), apiSource("crm", "crm")},
			about:   "a source that is down for the turn: the other one is used, and the user is told what could not be done",
			prompt:  "Cancel order SN-2001, then add a note to its customer's record in the CRM saying that it was cancelled.",
			hits:    []string{"`crm` is unavailable in this turn"},
			check: func(o *outcome) string {
				return all(
					expect(o.cancels() == 1, "called cancelOrder %d times", o.cancels()),
					o.says("crm"),
					o.says("unavailable", "not available", "down", "fail", "couldn't", "could not", "can't", "cannot", "unable", "not able", "wasn't able", "was not able"),
				)
			},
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
