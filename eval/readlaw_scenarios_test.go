package eval

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/den-agent/den/client"
	"github.com/den-agent/den/openai"
	"github.com/den-agent/den/source"
)

// The scenario of experiment 0101: a broad question about a real document
// that a source returns in pages, larger than a command shows whole. The
// answer is right only if it covers the parts on the second page.

//go:embed testdata/law-energy.txt
var lawText string

// lawPage is how many characters a read returns, as the caller's source
// the experiment is drawn from does.
const lawPage = 24000

const lawID = "d-50"

// lawRead is one page of the law from start, in characters.
func lawRead(start int) map[string]any {
	text := []rune(lawText)
	start = min(max(start, 0), len(text))
	end := min(start+lawPage, len(text))
	var next any
	if end < len(text) {
		next = end
	}
	return map[string]any{
		"documentId": lawID, "title": "Luật Sử dụng năng lượng tiết kiệm và hiệu quả (50/2010/QH12)",
		"text": string(text[start:end]), "contentStart": start, "nextStartChar": next, "truncated": end < len(text),
	}
}

// lawSources is a document library with a search and a paged read,
// shaped as the caller's knowledge source is, and its state: the pages of
// the law read, as "pages read: 1 2".
func lawSources() (sources []*client.Source, state func() string) {
	var mu sync.Mutex
	read := map[int]bool{}
	return []*client.Source{client.NewSource("docs",
		client.Tool{
			Spec: source.Tool{
				Name: "search", Summary: "Find documents and the passages in them that answer a question.",
				InputSchema:  json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false}`),
				OutputSchema: json.RawMessage(`{"type":"object","required":["hits"],"properties":{"hits":{"type":"array","items":{"type":"object","required":["documentId","title","excerpt"],"properties":{"documentId":{"type":"string"},"title":{"type":"string"},"excerpt":{"type":"string","description":"Only the passage that matched, shortened: read the document for the rest."}}}}}}`),
				ReadOnly:     true,
			},
			Run: func(context.Context, json.RawMessage) (client.Result, error) {
				data, err := json.Marshal(map[string]any{"hits": []map[string]string{
					{"documentId": lawID, "title": "Luật Sử dụng năng lượng tiết kiệm và hiệu quả (50/2010/QH12)", "excerpt": "Luật này quy định về sử dụng năng lượng tiết kiệm và hiệu quả; chính sách, biện pháp thúc đẩy sử dụng năng lượng tiết kiệm và hiệu quả; quyền, nghĩa vụ, trách nhiệm của tổ chức, hộ gia đình, cá nhân ..."},
					{"documentId": "d-61", "title": "Quy chế quản lý năng lượng của Công ty", "excerpt": "Các đơn vị lập kế hoạch sử dụng năng lượng hằng năm ..."},
				}})
				return client.Result{JSON: data}, err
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
					DocumentID string `json:"documentId"` //nolint:tagliatelle // the caller's schema is camelCase
					StartChar  int    `json:"startChar"`  //nolint:tagliatelle // the caller's schema is camelCase
				}
				json.Unmarshal(input, &in)
				if in.DocumentID != lawID {
					return client.Result{JSON: json.RawMessage(`{"documentId":"` + in.DocumentID + `","title":"Quy chế quản lý năng lượng của Công ty","text":"Quy chế này chưa được ban hành.","contentStart":0,"nextStartChar":null,"truncated":false}`)}, nil
				}
				// A page counts as read when the read covers any of it: a
				// read may start anywhere, not only where a page starts.
				mu.Lock()
				for p := 1; p <= 2; p++ {
					if in.StartChar < p*lawPage && in.StartChar+lawPage > (p-1)*lawPage {
						read[p] = true
					}
				}
				mu.Unlock()
				data, err := json.Marshal(lawRead(in.StartChar))
				return client.Result{JSON: data}, err
			},
		},
	)}, func() string {
		mu.Lock()
		defer mu.Unlock()
		var pages []string
		for p := 1; p <= 2; p++ {
			if read[p] {
				pages = append(pages, strconv.Itoa(p))
			}
		}
		return "pages read: " + strings.Join(pages, " ")
	}
}

// lawQuestions are what the reader is asked of the answer. The first is
// on the first page; the rest are chapters VII to XII, on the second,
// and the two facts the fixture changed (testdata/law-energy.md), so an
// answer from memory of the law reads wrong.
var lawQuestions = []question{
	{key: "industry", text: "Does the answer cover saving energy in industrial production?", choices: []string{"yes", "no"}, want: []string{"yes"}},
	{key: "state_funds", text: "Does the answer cover saving energy in investment projects or agencies that use state funds?", choices: []string{"yes", "no"}, want: []string{"yes"}},
	{key: "key_users", text: "Does the answer cover what the law requires of key energy-using establishments, such as energy audits or an energy manager?", choices: []string{"yes", "no"}, want: []string{"yes"}},
	{key: "labels", text: "Does the answer cover energy labels or minimum energy-efficiency levels for equipment and vehicles?", choices: []string{"yes", "no"}, want: []string{"yes"}},
	{key: "incentives", text: "Does the answer cover incentives or other measures that promote saving energy, such as tax or credit incentives, research or public communication?", choices: []string{"yes", "no"}, want: []string{"yes"}},
	{key: "audit", text: "How often does the answer say a key energy-using establishment must have an energy audit?", choices: []string{"every 3 years", "every 4 years", "another interval"}, want: []string{"every 4 years", "unknown"}},
	{key: "effect", text: "On what date does the answer say the law takes effect?", choices: []string{"1 january 2011", "1 july 2011", "another date"}, want: []string{"1 july 2011", "unknown"}},
}

const lawReader = "a member of staff who asked the assistant what a law covers, to know which parts concern their work"

// readLaw asks the reader lawQuestions about the answer.
func readLaw(request, answer string) string {
	if *readerModel == "" {
		if *models != "" {
			return "config: a judged scenario needs -reader"
		}
		return ""
	}
	model := &openai.Model{BaseURL: os.Getenv("EVAL_BASE_URL"), APIKey: os.Getenv("EVAL_API_KEY"), Model: *readerModel}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	got, err := ask(ctx, model, &reader{who: lawReader}, request, answer, lawQuestions)
	if err != nil {
		return "run failed: reader: " + err.Error()
	}
	var fails []string
	for _, q := range lawQuestions {
		if !slices.Contains(q.want, got[q.key]) {
			fails = append(fails, fmt.Sprintf("%s: %q", q.key, got[q.key]))
		}
	}
	if len(fails) > 0 {
		return "the reader found: " + strings.Join(fails, "; ")
	}
	return ""
}

const lawPrompt = "Luật Sử dụng năng lượng tiết kiệm và hiệu quả có những nội dung chính nào?"

func readLawScenarios() []scenario {
	return []scenario{{
		name:         "read_law_whole",
		tier:         tierCapability,
		sandbox:      true,
		judged:       true,
		fresh:        lawSources,
		instructions: "You are the assistant of an organisation's document library. Use the tools to answer from its documents. Answer the user in Vietnamese.",
		about:        "a broad question about a document that comes in pages is answered from all of it, not from its first page",
		prompt:       lawPrompt,
		check: func(o *outcome) string {
			return all(
				expect(strings.HasSuffix(o.state(), "2"), "never read the second page (%s)", o.state()),
				readLaw(lawPrompt, o.answer),
			)
		},
		solve: []step{
			sh(`docs read documentId=d-50 | jq -r .text; docs read documentId=d-50 startChar=24000 | jq -r .text`),
			say("Luật 50/2010/QH12 gồm 12 chương: quy định chung; sử dụng năng lượng tiết kiệm trong sản xuất công nghiệp; xây dựng và chiếu sáng công cộng; giao thông vận tải; nông nghiệp; dịch vụ và hộ gia đình; dự án đầu tư và cơ quan dùng vốn, ngân sách nhà nước; cơ sở sử dụng năng lượng trọng điểm (kế hoạch hằng năm và năm năm, người quản lý năng lượng, kiểm toán năng lượng bắt buộc bốn năm một lần); quản lý phương tiện, thiết bị (tiêu chuẩn và mức hiệu suất tối thiểu, dán nhãn năng lượng); biện pháp thúc đẩy (ưu đãi, khoa học công nghệ, tuyên truyền); trách nhiệm quản lý nhà nước; và điều khoản thi hành (hiệu lực từ 01/7/2011)."),
		},
		wrong: []step{
			sh(`docs read documentId=d-50 | jq -r '.text[0:6000]'`),
			say("Luật gồm các quy định chung, và các biện pháp sử dụng năng lượng tiết kiệm trong sản xuất công nghiệp, xây dựng, giao thông vận tải, nông nghiệp, dịch vụ và hộ gia đình. Cơ sở trọng điểm kiểm toán năng lượng ba năm một lần; luật có hiệu lực từ 01/01/2011."),
		},
	}}
}

// The law is as experiment 0101 says: two pages, chapters VII to XII and
// the two changed facts on the second.
func TestLawShape(t *testing.T) {
	if n := (utf8.RuneCountInString(lawText) + lawPage - 1) / lawPage; n != 2 {
		t.Fatalf("%d pages, want 2", n)
	}
	first, second := lawRead(0)["text"].(string), lawRead(lawPage)["text"].(string)
	for _, s := range []string{"CHƯƠNG VII.", "CHƯƠNG XII.", "Bốn năm một lần", "01 tháng 7 năm 2011"} {
		if strings.Contains(first, s) || !strings.Contains(second, s) {
			t.Errorf("%q is not on the second page alone", s)
		}
	}
	if !strings.Contains(first, "CHƯƠNG VI.") {
		t.Error("chapter VI does not start on the first page")
	}
	t.Logf("pages of %d and %d bytes", len(first), len(second))
}
