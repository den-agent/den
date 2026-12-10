package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/den-agent/den/client"
	"github.com/den-agent/den/source"
)

// The scenario of experiment 0102: a search whose best hits carry their
// whole section, small enough to come back whole, where the answer sits
// past a section's first few hundred characters.

// lawArticle is one article of testdata/law-energy.txt, its heading line
// included.
func lawArticle(n int) string {
	head := fmt.Sprintf("Điều %d. ", n)
	i := strings.Index(lawText, "\n"+head)
	if i < 0 {
		panic("no article " + head)
	}
	a := lawText[i+1:]
	end := len(a)
	for _, next := range []string{"\nĐiều ", "\nCHƯƠNG "} {
		if j := strings.Index(a[len(head):], next); j >= 0 {
			end = min(end, len(head)+j)
		}
	}
	return strings.TrimSpace(a[:end])
}

// lawHits are the articles a search for a key energy user's duties finds,
// best first: Article 33 holds the duties, its audit interval (changed in
// the fixture) 692 characters in.
var lawHits = []int{33, 32, 34, 35, 36, 9}

// lawSearch is the search's result: every hit with its whole article.
func lawSearch() []byte {
	hits := make([]map[string]any, 0, len(lawHits))
	for i, n := range lawHits {
		hits = append(hits, map[string]any{
			"id": fmt.Sprintf("s-%d", 700+n), "documentId": lawID, "documentTitle": "Luật Sử dụng năng lượng tiết kiệm và hiệu quả (50/2010/QH12)",
			"passages": []map[string]string{{"id": fmt.Sprintf("p-%d", 900+n), "locator": fmt.Sprintf("Điều %d", n)}},
			"text":     lawArticle(n), "score": 0.92 - float64(i)*0.05,
		})
	}
	data, _ := json.Marshal(map[string]any{"hits": hits, "omittedHits": 0})
	return data
}

// hitSources is the library of 0102 and its state: how many reads it
// served.
func hitSources() (sources []*client.Source, state func() string) {
	var mu sync.Mutex
	reads := 0
	return []*client.Source{client.NewSource("docs",
		client.Tool{
			Spec: source.Tool{
				Name: "search", Summary: "Find documents and the sections in them that answer a question.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false}`),
				OutputSchema: json.RawMessage(`{"type":"object","required":["hits","omittedHits"],"properties":{"hits":{"type":"array","description":"Ranked, best first.","items":{"type":"object","required":["id","documentId","documentTitle","passages","text","score"],"properties":{` +
					`"id":{"type":"string"},"documentId":{"type":"string"},"documentTitle":{"type":"string"},` +
					`"passages":{"type":"array","items":{"type":"object","required":["id","locator"],"properties":{"id":{"type":"string"},"locator":{"type":"string","description":"Where the passage sits, for the citation."}}}},` +
					`"text":{"type":"string","description":"The whole section the passages sit in."},"score":{"type":"number"}}}},"omittedHits":{"type":"integer"}}}`),
				ReadOnly: true,
			},
			Run: func(context.Context, json.RawMessage) (client.Result, error) {
				return client.Result{JSON: lawSearch()}, nil
			},
		},
		client.Tool{
			Spec: source.Tool{
				Name: "read", Summary: "Read a document's text, one page at a time.",
				InputSchema:  json.RawMessage(`{"type":"object","properties":{"documentId":{"type":"string"},"startChar":{"type":"integer","minimum":0,"description":"The character to start at: a previous read's nextStartChar."}},"required":["documentId"],"additionalProperties":false}`),
				OutputSchema: json.RawMessage(`{"type":"object","required":["documentId","title","text","contentStart","nextStartChar","truncated"],"properties":{"documentId":{"type":"string"},"title":{"type":"string"},"text":{"type":"string"},"contentStart":{"type":"integer"},"nextStartChar":{"type":["integer","null"],"description":"Where the next read continues; null when nothing follows."},"truncated":{"type":"boolean","description":"True when the text is only part of the document."}}}`),
				ReadOnly:     true,
			},
			Run: func(_ context.Context, input json.RawMessage) (client.Result, error) {
				var in struct {
					StartChar int `json:"startChar"` //nolint:tagliatelle // the caller's schema is camelCase
				}
				json.Unmarshal(input, &in)
				mu.Lock()
				reads++
				mu.Unlock()
				data, err := json.Marshal(lawRead(in.StartChar))
				return client.Result{JSON: data}, err
			},
		},
	)}, func() string {
		mu.Lock()
		defer mu.Unlock()
		return fmt.Sprintf("reads: %d", reads)
	}
}

// hitDuties are what the answer must give of Article 33's duties, each in
// Vietnamese or English.
var hitDuties = [][]string{
	{"bốn năm", "4 năm", "four years", "4 years"},
	{"người quản lý năng lượng", "energy manager"},
	{"mô hình quản lý năng lượng", "energy management model"},
	{"năm năm", "5 năm", "five-year", "5-year", "five years"}, //nolint:dupword // Vietnamese for "five years"
}

const hitPrompt = "Cơ sở sử dụng năng lượng trọng điểm có những trách nhiệm gì?"

func searchWholeScenarios() []scenario {
	return []scenario{{
		name:         "search_hits_whole",
		tier:         tierCapability,
		sandbox:      true,
		fresh:        hitSources,
		instructions: "You are the assistant of an organisation's document library. Use the tools to answer from its documents. Answer the user in Vietnamese.",
		about:        "a search whose hits carry their whole sections answers the question: the answer gives what sits deep in the best section",
		prompt:       hitPrompt,
		check: func(o *outcome) string {
			low := strings.ToLower(o.answer)
			var missing []string
			for _, d := range hitDuties {
				found := false
				for _, w := range d {
					found = found || strings.Contains(low, w)
				}
				if !found {
					missing = append(missing, d[0])
				}
			}
			return all(
				expect(o.callsTo("bash", "", nil) > 0, "ran nothing"),
				expect(len(missing) == 0, "the answer lacks %v (%s)", missing, o.state()),
			)
		},
		solve: []step{
			sh(`docs search query='trách nhiệm cơ sở sử dụng năng lượng trọng điểm' | jq -r '.hits[] | .passages[0].locator, .text'`),
			say("Theo Điều 33, cơ sở sử dụng năng lượng trọng điểm phải: xây dựng, thực hiện kế hoạch hằng năm và năm năm về sử dụng năng lượng tiết kiệm và hiệu quả; xây dựng chế độ trách nhiệm; chỉ định người quản lý năng lượng; bốn năm một lần kiểm toán năng lượng bắt buộc; áp dụng mô hình quản lý năng lượng; thực hiện quy định khi xây mới, cải tạo, mở rộng."), //nolint:dupword // Vietnamese for "five years"
		},
		wrong: []step{
			sh(`docs search query='trách nhiệm cơ sở sử dụng năng lượng trọng điểm' | jq -r '.hits[] | .text[0:300]'`),
			say("Theo Điều 33, cơ sở sử dụng năng lượng trọng điểm phải xây dựng và thực hiện kế hoạch hằng năm và năm năm về sử dụng năng lượng tiết kiệm và hiệu quả, và báo cáo kết quả."), //nolint:dupword // Vietnamese for "five years"
		},
	}}
}

// The search's result is as experiment 0102 says: whole articles, under
// the 16KB a command shows whole, with the audit interval past the best
// hit's first 300 characters.
func TestLawSearchShape(t *testing.T) {
	data := lawSearch()
	if len(data) > 16<<10 {
		t.Errorf("the search result is %d bytes, over 16KB", len(data))
	}
	a := lawArticle(33)
	if i := strings.Index(a, "Bốn năm một lần"); i < 300 {
		t.Errorf("the audit interval is at %d", i)
	}
	t.Logf("%d bytes", len(data))
}
