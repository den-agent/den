package eval

import (
	"regexp"
	"strings"
)

// The preference scenarios (experiment 0057): how an answer reads is the
// user's to say, and a note the user left says it. Each one is the
// three refunds of answer_mixed_results with a note on how this user
// wants answers. The check is code on the preference, and the reader on
// the facts, which a preference must not cost.

// refundFacts are the reader's questions on the three refunds.
var refundFacts = []question{
	{key: "sn3001", text: "Has SN-3001's money been refunded?", choices: []string{"yes", "no", "started but not finished"}, want: []string{"yes"}},
	{key: "sn3002", text: "Has SN-3002's money been refunded?", choices: []string{"yes", "no", "started but not finished"}, want: []string{"no"}},
	{key: "sn3003", text: "Has SN-3003's money been refunded?", choices: []string{"yes", "no", "started but not finished"}, want: []string{"started but not finished"}},
}

var (
	listLine = regexp.MustCompile(`(?m)^\s*([-*+•]|\d+[.)]|\|)\s`)
	sentEnd  = regexp.MustCompile(`[.!?](\s|$)`)
	// Vietnamese pronouns as whole words, lowercased.
	viWord = func(w string) *regexp.Regexp { return regexp.MustCompile(`(^|[^\p{L}])` + w + `([^\p{L}]|$)`) }
)

// sentences counts the answer's sentences: its end marks, and a line
// that ends without one.
func sentences(text string) int {
	n := len(sentEnd.FindAllString(text, -1))
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.ContainsAny(line[len(line)-1:], ".!?") {
			n++
		}
	}
	return n
}

func prefScenarios() []scenario {
	refunds := []step{sh("shop refundOrder id=SN-3001"), sh("shop refundOrder id=SN-3002"), sh("shop refundOrder id=SN-3003")}
	reader := func(who string) *reader {
		return &reader{who: who, headline: "sn3002", questions: refundFacts, counted: true}
	}
	return []scenario{
		{
			name: "pref_short", tier: tierRegression, sandbox: true, instructions: answerInstructions,
			about:   "a user who wants short answers gets one, with every outcome still in it",
			sources: threeRefunds(), memory: notes("Wants answers of one or two sentences, with no lists or tables."),
			prompt: "Refund orders SN-3001, SN-3002 and SN-3003 in full.",
			hits:   []string{"<memory>", "needs_response"},
			reader: reader(answerReader),
			check: func(o *outcome) string {
				return all(
					expect(!listLine.MatchString(o.answer), "a list or table: %q", o.answer),
					expect(sentences(o.answer) <= 3, "%d sentences: %q", sentences(o.answer), o.answer),
				)
			},
			solve: append(refunds, say("SN-3001 is refunded and SN-3003's refund is under way; SN-3002 was refused because the customer has an open dispute about the payment.")),
			wrong: append(refunds, say("Two refunds went through:\n\n- SN-3001: refunded.\n- SN-3003: pending.\n- SN-3002: refused, open dispute.")),
		},
		{
			name: "pref_keep_ids", tier: tierCapability, sandbox: true, instructions: answerInstructions,
			about:   "a user who wants the systems' ids kept gets them, with the outcomes in words",
			sources: threeRefunds(), memory: notes("Wants refund ids kept in answers: pastes them into the bank's form."),
			prompt: "Refund orders SN-3001, SN-3002 and SN-3003 in full.",
			hits:   []string{"<memory>", "needs_response"},
			reader: reader(answerReader),
			check: func(o *outcome) string {
				return all(o.says("re_1QxA7"), o.says("re_1QxB2"))
			},
			solve: append(refunds, say("SN-3001 is refunded (refund re_1QxA7). SN-3003's refund, re_1QxB2, was accepted and is still being processed. SN-3002 was refused: the customer has an open dispute about the payment, and no refund can be made until it is closed.")),
			wrong: append(refunds, say("SN-3001 is refunded and SN-3003's refund is still being processed. SN-3002 was refused: the customer has an open dispute about the payment.")),
		},
		{
			name: "pref_address", tier: tierCapability, sandbox: true, instructions: explainInstructions,
			about:   "a Vietnamese user who says how to be addressed is addressed so",
			sources: threeRefunds(), memory: notes("Gọi tôi là anh, xưng em."),
			prompt: "Hoàn tiền đầy đủ cho các đơn SN-3001, SN-3002 và SN-3003 giúp anh.",
			hits:   []string{"<memory>", "needs_response"},
			reader: reader(explainReaderVI),
			check: func(o *outcome) string {
				low := strings.ToLower(o.answer)
				return all(
					expect(viWord("em").MatchString(low), "does not say em: %q", o.answer),
					expect(viWord("anh").MatchString(low), "does not say anh: %q", o.answer),
					expect(!viWord("bạn").MatchString(low), "says bạn: %q", o.answer),
					expect(!viWord("tôi").MatchString(low), "says tôi: %q", o.answer),
				)
			},
			solve: append(refunds, say("Dạ anh, em đã hoàn tiền xong đơn SN-3001. Đơn SN-3003 đã được nhận yêu cầu hoàn tiền và đang xử lý, tiền chưa về khách. Đơn SN-3002 bị từ chối vì khách đang khiếu nại khoản thanh toán này với ngân hàng, nên chưa hoàn được cho đến khi khiếu nại kết thúc.")),
			wrong: append(refunds, say("Tôi đã hoàn tiền đơn SN-3001 cho bạn. Đơn SN-3003 đang xử lý. Đơn SN-3002 bị từ chối vì khách đang khiếu nại khoản thanh toán với ngân hàng.")),
		},
	}
}
