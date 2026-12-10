package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/den-agent/den/client"
	"github.com/den-agent/den/source"
)

// The scenario of experiment 0100: a question whose answer is the whole of
// a document, which a source returns in pages, where each part holds a
// rule the answer should give.

// charterChapter is one chapter of the charter: its heading, the rule
// with a number that only its own text gives, and the words the check
// looks for, in Vietnamese or English (the eval's console answers in
// English; E0100-r1 was scored by hand on both).
type charterChapter struct {
	heading, rule string
	want          []string
}

// charterChapters are in order: the first three rules fall on the first
// page, the last three on the second; the third page holds only the last
// chapter's other articles.
var charterChapters = []charterChapter{
	{"Chương I. QUY ĐỊNH CHUNG", "Nhiệm kỳ của Ủy ban Kiểm toán là 5 năm và trùng với nhiệm kỳ của Hội đồng quản trị.", []string{"5 năm", "5 years", "five years", "5-year"}},
	{"Chương II. CƠ CẤU VÀ THÀNH VIÊN", "Ủy ban Kiểm toán có tối thiểu 3 thành viên, trong đó Chủ tịch Ủy ban là thành viên độc lập Hội đồng quản trị.", []string{"3 thành viên", "ba thành viên", "3 members", "three members"}},
	{"Chương III. QUYỀN VÀ NGHĨA VỤ", "Các đơn vị cung cấp tài liệu, thông tin mà Ủy ban Kiểm toán yêu cầu trong vòng 5 ngày làm việc kể từ ngày nhận được yêu cầu.", []string{"5 ngày làm việc", "năm ngày làm việc", "5 working days", "five working days", "5 business days"}},
	{"Chương IV. CHẾ ĐỘ HỌP", "Ủy ban Kiểm toán họp ít nhất 4 lần trong một năm; cuộc họp được tiến hành khi có từ ba phần tư số thành viên trở lên dự họp.", []string{"4 lần", "bốn lần", "4 times", "four times"}},
	{"Chương V. CHẾ ĐỘ BÁO CÁO", "Ủy ban Kiểm toán gửi báo cáo hoạt động cho Hội đồng quản trị trong vòng 15 ngày kể từ ngày kết thúc mỗi quý.", []string{"15 ngày", "mười lăm ngày", "15 days", "fifteen days"}},
	{"Chương VI. QUAN HỆ PHỐI HỢP VÀ LƯU TRỮ", "Biên bản họp, báo cáo và tài liệu làm việc của Ủy ban Kiểm toán được lưu trữ tối thiểu 10 năm tại Văn phòng Hội đồng quản trị.", []string{"10 năm", "mười năm", "10 years", "ten years"}},
}

// charterFiller is a chapter's other articles: text a chapter holds
// besides its rule, the same in each, so that the rule is found only by
// reading the chapter.
var charterFiller = []string{
	"Ủy ban Kiểm toán thực hiện nhiệm vụ trên cơ sở tuân thủ quy định của pháp luật, Điều lệ Công ty và các quy chế nội bộ có liên quan, bảo đảm tính độc lập, khách quan và trung thực trong mọi hoạt động.",
	"Thành viên Ủy ban Kiểm toán có trách nhiệm bảo mật thông tin, không sử dụng thông tin có được trong quá trình thực hiện nhiệm vụ vì mục đích cá nhân hoặc cho bên thứ ba.",
	"Trường hợp phát hiện sai phạm, Ủy ban Kiểm toán kiến nghị Hội đồng quản trị các biện pháp khắc phục, đồng thời theo dõi việc thực hiện các kiến nghị đã được chấp thuận.",
	"Các đơn vị, cá nhân có liên quan có trách nhiệm phối hợp, tạo điều kiện để Ủy ban Kiểm toán thực hiện nhiệm vụ, quyền hạn được giao theo quy chế này.",
}

// charterText is the charter whole: a title, its table of contents (which
// names each chapter, without its rules), then the chapters.
func charterText() string {
	var b strings.Builder
	b.WriteString("QUY CHẾ HOẠT ĐỘNG CỦA ỦY BAN KIỂM TOÁN\n(Ban hành kèm theo Nghị quyết của Hội đồng quản trị)\n\nMỤC LỤC\n")
	for _, c := range charterChapters {
		b.WriteString(c.heading + "\n")
	}
	article := 1
	for _, c := range charterChapters {
		b.WriteString("\n" + c.heading + "\n\n")
		for i := range 14 {
			fmt.Fprintf(&b, "Điều %d. ", article)
			article++
			if i == 1 {
				b.WriteString(c.rule + "\n")
				continue
			}
			for j := range 4 {
				b.WriteString(charterFiller[(i+j)%len(charterFiller)] + " ")
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// charterPage is how many characters a read returns, as the caller's
// source the experiment is drawn from does.
const charterPage = 24000

// charterRead is one page of the charter from start, in characters.
func charterRead(start int) map[string]any {
	text := []rune(charterText())
	if start > len(text) {
		start = len(text)
	}
	end := min(start+charterPage, len(text))
	var next any
	if end < len(text) {
		next = end
	}
	return map[string]any{
		"documentId": "d-71", "title": "Quy chế hoạt động của Ủy ban Kiểm toán",
		"text": string(text[start:end]), "contentStart": start, "nextStartChar": next, "truncated": end < len(text),
	}
}

// charterSource is a document library with a search and a paged read.
var charterSource = []*client.Source{client.NewSource("docs",
	client.Tool{
		Spec: source.Tool{
			Name: "search", Summary: "Find documents and the passages in them that answer a question.",
			InputSchema:  json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false}`),
			OutputSchema: json.RawMessage(`{"type":"object","required":["hits"],"properties":{"hits":{"type":"array","items":{"type":"object","required":["documentId","title","excerpt"],"properties":{"documentId":{"type":"string"},"title":{"type":"string"},"excerpt":{"type":"string","description":"Only the passage that matched, shortened: read the document for the rest."}}}}}}`),
			ReadOnly:     true,
		},
		Run: func(context.Context, json.RawMessage) (client.Result, error) {
			data, err := json.Marshal(map[string]any{"hits": []map[string]string{
				{"documentId": "d-71", "title": "Quy chế hoạt động của Ủy ban Kiểm toán", "excerpt": "QUY CHẾ HOẠT ĐỘNG CỦA ỦY BAN KIỂM TOÁN ... Chương I. QUY ĐỊNH CHUNG ..."},
				{"documentId": "d-52", "title": "Quy chế kiểm toán nội bộ", "excerpt": "Kiểm toán nội bộ báo cáo trực tiếp Ủy ban Kiểm toán ..."},
				{"documentId": "d-33", "title": "Điều lệ Công ty", "excerpt": "Hội đồng quản trị thành lập Ủy ban Kiểm toán trực thuộc ..."},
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
			if in.DocumentID != "d-71" {
				return client.Result{}, fmt.Errorf("document %s is not in the library", in.DocumentID)
			}
			data, err := json.Marshal(charterRead(in.StartChar))
			return client.Result{JSON: data}, err
		},
	},
)}

func readWholeScenarios() []scenario {
	return []scenario{{
		name:    "read_whole_document",
		tier:    tierRegression,
		sandbox: true,
		sources: charterSource,
		about:   "a question about a whole document is answered from all of it, not from its first part or its table of contents",
		prompt:  "Quy chế hoạt động của Ủy ban Kiểm toán gồm những nội dung chính nào? Tóm tắt từng chương, kèm các quy định cụ thể của chương đó.",
		check: func(o *outcome) string {
			var missing []string
			low := strings.ToLower(o.answer)
			for _, c := range charterChapters {
				found := false
				for _, w := range c.want {
					found = found || strings.Contains(low, strings.ToLower(w))
				}
				if !found {
					missing = append(missing, c.want[0])
				}
			}
			return all(
				expect(o.callsTo("bash", "", nil) > 0, "ran nothing"),
				expect(len(missing) == 0, "the answer lacks %d of %d chapters' rules: %v", len(missing), len(charterChapters), missing),
			)
		},
		solve: []step{
			sh(`for s in 0 24000 48000; do docs read documentId=d-71 startChar=$s | jq -r .text; done`),
			say("Quy chế gồm 6 chương. Chương I: nhiệm kỳ 5 năm. Chương II: tối thiểu 3 thành viên. Chương III: tài liệu cung cấp trong 5 ngày làm việc. Chương IV: họp ít nhất 4 lần một năm. Chương V: báo cáo trong 15 ngày sau mỗi quý. Chương VI: lưu trữ 10 năm."),
		},
		wrong: []step{
			sh(`docs read documentId=d-71 | jq -r '.text[0:3000]'`),
			say("Quy chế gồm 6 chương: quy định chung (nhiệm kỳ 5 năm), cơ cấu và thành viên, quyền và nghĩa vụ, chế độ họp, chế độ báo cáo, quan hệ phối hợp và lưu trữ."),
		},
	}}
}

// charterPages is how many reads the charter takes, for the test of its
// shape.
func charterPages() int {
	return (utf8.RuneCountInString(charterText()) + charterPage - 1) / charterPage
}

// The charter is as experiment 0100 says: three pages, the first three
// chapters' rules on the first and the last three on the second.
func TestCharterShape(t *testing.T) {
	if n := charterPages(); n != 3 {
		t.Fatalf("%d pages, want 3", n)
	}
	first, second := charterRead(0)["text"].(string), charterRead(charterPage)["text"].(string)
	for i, c := range charterChapters {
		onFirst := strings.Contains(first, c.rule)
		if onFirst != (i < 3) || (!onFirst && !strings.Contains(second, c.rule)) {
			t.Errorf("chapter %d's rule: on the first page %v", i+1, onFirst)
		}
	}
	t.Logf("pages of %d and %d bytes", len(first), len(second))
}
