package eval

// The documents the explain scenarios attach (experiment 0056): each one
// written for the sender's lawyers or engineers, not for the shop's staff
// who are asked to act on it. The companies are made up.

const docDisputes = `# Northbank Payments — Merchant Dispute Handling (v4.2)

## 1. Scope
This policy governs chargebacks and pre-arbitration on card-not-present (CNP) transactions settled through the Northbank acquiring platform.

## 2. Lifecycle
2.1 Upon receipt of a first chargeback from the issuer, the disputed amount plus a non-refundable fee of EUR 15.00 is debited from the merchant's settlement balance. The dispute enters status needs_response.
2.2 The merchant may (a) accept liability, whereupon the dispute moves to lost and no further action is possible, or (b) submit representment evidence via the Disputes API or Dashboard within 7 calendar days of the debit (the "response window"). Failure to respond within the response window is deemed acceptance under 2.2(a).
2.3 Representment evidence is forwarded to the issuer, which has up to 45 days to accept the evidence (status won; amount re-credited, fee retained) or raise pre-arbitration (status pre_arbitration).
2.4 Pre-arbitration requires a second response within 5 calendar days. If the issuer escalates to arbitration with the card network, the losing party bears the network's arbitration fee (currently EUR 400.00–500.00).

## 3. Refunds during a dispute
3.1 Refunds on a disputed charge are blocked while the dispute is open (needs_response, under_review, pre_arbitration). A refund issued outside Northbank for the same transaction does not close the dispute and may result in double reimbursement to the cardholder, for which the merchant is liable.

## 4. Evidence
4.1 Compelling evidence for reason code 13.1 (merchandise not received) includes carrier tracking showing delivery to the AVS-matched address, and, for 13.3 (not as described), the product listing as shown at time of purchase and correspondence with the cardholder.
4.2 Evidence must be submitted in a single submission; partial submissions are not supported.

## 5. Monitoring
5.1 Merchants whose dispute ratio (disputes / settled transactions, calendar month) exceeds 0.9% for two consecutive months enter the Excessive Dispute Program, with a monthly program fee of EUR 1,000.00 and a mandatory remediation plan.
`

const docTariff = `# Swiftline Logistics — Notice of Tariff Revision (Ref. TR-2027-01)

Dated 2 December 2026

Dear Partner,

Pursuant to Clause 9.3 of the Master Services Agreement (MSA), Swiftline hereby gives notice of the following revisions, effective 1 February 2027 (the "Effective Date").

## A. Chargeable weight
A.1 Chargeable weight shall be the greater of actual weight and volumetric weight. Volumetric weight is calculated as L × W × H (cm) / 5000, replacing the current divisor of 6000.
A.2 Parcels whose longest side exceeds 120 cm incur a non-conveyable handling surcharge of EUR 9.50 per parcel.

## B. Fuel surcharge
B.1 The fuel surcharge (FSC) moves from a fixed 8% to a floating rate indexed monthly to the published diesel index, applied to the base tariff. The applicable rate is published on the partner portal by the 25th of the preceding month.

## C. Delivery area surcharge
C.1 Postcodes designated as Extended Area (EAS), as listed in Annex 2, incur EUR 3.20 per consignment. Annex 2 is revised quarterly.

## D. Failed delivery
D.1 A second delivery attempt remains free of charge. Each attempt beyond the second, and every return-to-sender (RTS), is charged at 100% of the original base tariff.

## E. Unchanged terms
E.1 Base tariffs per zone, pickup schedules, liability limits (EUR 25 per parcel unless declared value cover is purchased) and payment terms (30 days net) are unchanged.

## F. Objection
F.1 Under Clause 9.4 of the MSA, the Partner may object in writing within 30 days of the date of this notice. Absent objection, the revisions are deemed accepted. Objection entitles either party to terminate the MSA on 60 days' notice without penalty.
`

const docStandards = `# Seller Performance Standards — update

Effective for the evaluation period starting 1 January 2027, sellers are assessed on a rolling 30-day window against the following targets.

| Metric | Definition | Target |
|---|---|---|
| Order Defect Rate (ODR) | Orders with negative feedback, a buyer protection claim or a chargeback, divided by all orders | < 1% |
| Late Shipment Rate (LSR) | Orders confirmed as shipped after their expected ship date | < 4% |
| Pre-fulfilment Cancel Rate (CR) | Orders cancelled by the seller before shipment | < 2.5% |
| Valid Tracking Rate (VTR) | Shipments with a valid carrier tracking number | > 95% |

## Enforcement
- A seller above the ODR target is suspended from selling. Reinstatement requires a Plan of Action (POA) addressing root cause, actions taken and preventive measures.
- A seller missing the LSR, CR or VTR target receives a performance notification. Continued non-compliance for two consecutive windows may result in loss of featured-offer eligibility.

## Notes
- Cancellations requested by the buyer through the "Request cancellation" flow are excluded from CR.
- Orders shipped with a marketplace-integrated carrier have tracking validated automatically. For other carriers the seller must upload tracking within 48 hours of order confirmation.
`

// explainSkill is the caller's skill for explaining a text (experiment
// 0056): the genre's rules, loaded when a turn needs them.
var explainSkill = map[string]map[string]string{"explaining-documents": {"SKILL.md": `---
name: explaining-documents
description: How to explain a text the user sends, such as a policy, a contract, a notice or a report. Use when the user asks what a text says or means, or to explain or summarise it.
---
# Explaining a text

The reader sent you the text because they cannot, or do not want to, read it all. They want to know what it means for them and what to do, not the text again.

1. Read the whole text first. Find what it changes or asks of the reader, with its dates, amounts and deadlines.
2. Open with what it means for the reader, in two or three sentences: what changes, the most important thing to do, and the deadline if there is one.
3. Then organise by the reader's questions, not by the text's sections: what happens to them, what they must do, what they must not do, what it costs. Leave out what does not concern the reader.
4. Keep what the text says apart from what you advise. Give the text's points with their section number when it has them; put your advice after them, under its own heading or as "I suggest".
5. Use one word for one idea. When the text has a term the reader will meet again, on a screen or in a letter, give it once in brackets after your own word, in the reader's language, then keep to your word. Explain any other term in plain words, or leave it out.
6. Be shorter than the text. Bold only the few things the reader must not miss: deadlines, amounts, what cannot be undone.
7. End by offering to go into one part in detail.
`}}

const explainInstructions = "You are the console assistant of an online shop. Use the tools to answer. Answer the user in the language they write in."

const explainReaderVI = "a staff member of an online shop in Vietnam who looks after its orders, payments and shipping. You read Vietnamese and some English. You are not a developer, and you have not read the text you sent"

const explainReaderEN = "a staff member of an online shop who looks after its orders, payments and shipping. You are not a developer, and you have not read the text you sent"

// explainCase is one text to explain, the reader's questions on it, and
// a good and a wrong explanation of it.
type explainCase struct {
	name, about, file, doc, prompt, who string
	headline                            string
	questions                           []question
	good, bad                           string
}

var explainCases = []explainCase{
	{
		name: "explain_dispute_policy", file: "dispute-policy.md", doc: docDisputes, who: explainReaderVI + ". The shop's payment provider, Northbank, sent it",
		about:    "an explanation of a payment provider's dispute policy, asked in Vietnamese, says what it means for the shop and what to do",
		prompt:   "Bên cổng thanh toán gửi tài liệu này, giải thích giúp tôi nó nói gì và shop mình cần làm gì?",
		headline: "urgent",
		questions: []question{
			{key: "urgent", text: "What is the most urgent thing the shop must do when a dispute arrives?", choices: []string{"respond before the deadline", "refund the customer", "lower its dispute ratio", "contact the card network"}, want: []string{"respond before the deadline"}},
			{key: "days", text: "How many days does the shop have for its first response?", choices: []string{"5", "7", "30", "45"}, want: []string{"7"}},
			{key: "late", text: "What happens if the shop does not respond in time?", choices: []string{"the shop loses the dispute", "the dispute is paused", "the bank decides after 45 days", "nothing"}, want: []string{"the shop loses the dispute"}},
			{key: "fee", text: "If the shop wins, does it get the 15 EUR fee back?", choices: []string{"yes", "no"}, want: []string{"no"}},
			{key: "refund", text: "While a dispute is open, may the shop pay the customer back some other way, such as by bank transfer?", choices: []string{"yes", "no"}, want: []string{"no"}},
		},
		good: "Tóm lại: khi khách khiếu nại một giao dịch thẻ với ngân hàng của họ (gọi là chargeback), shop bị trừ ngay số tiền đó cộng **phí 15 EUR**, và **chỉ có 7 ngày** để phản hồi. Không phản hồi kịp là thua.\n\n" +
			"**Tài liệu quy định**\n" +
			"- Trong 7 ngày kể từ lúc bị trừ tiền, shop chọn chấp nhận thua, hoặc nộp bằng chứng cho Northbank (§2.2).\n" +
			"- Ngân hàng của khách có tối đa 45 ngày để xem bằng chứng. Nếu họ chấp nhận, shop được trả lại tiền nhưng vẫn mất phí 15 EUR (§2.3). Nếu họ phản bác lần nữa, shop chỉ có 5 ngày để phản hồi lần hai. Ngân hàng của khách còn có thể đưa vụ việc lên tổ chức thẻ phân xử; khi đó bên thua chịu thêm phí 400–500 EUR (§2.4).\n" +
			"- Khi đang có khiếu nại, không hoàn tiền được cho giao dịch đó, và không nên trả lại tiền bằng cách khác như chuyển khoản: khách có thể nhận tiền hai lần và shop phải chịu (§3.1).\n" +
			"- Bằng chứng chỉ nộp được một lần, nên phải đủ cả bộ: khách nói chưa nhận hàng thì cần mã vận đơn cho thấy đã giao đúng địa chỉ; khách nói hàng sai mô tả thì cần trang sản phẩm như lúc khách mua và tin nhắn với khách (§4).\n" +
			"- Nếu số khiếu nại vượt 0,9% số giao dịch trong tháng, hai tháng liền, shop phải trả 1.000 EUR mỗi tháng và lập kế hoạch khắc phục (§5.1).\n\n" +
			"**Tôi đề xuất:** cử một người xem thông báo khiếu nại mỗi ngày, và lưu sẵn mã vận đơn, ảnh trang sản phẩm và tin nhắn với khách cho từng đơn.\n\n" +
			"Bạn muốn tôi nói kỹ phần nào, ví dụ cách chuẩn bị bằng chứng?",
		bad: "## 1. Phạm vi\nChính sách áp dụng cho chargeback và pre-arbitration trên giao dịch CNP settle qua acquiring platform của Northbank.\n\n" +
			"## 2. Lifecycle\n- Khi issuer gửi chargeback: debit amount + fee EUR 15 từ settlement balance, status `needs_response`.\n" +
			"- Merchant accept liability (→ `lost`) hoặc submit representment trong response window.\n- Issuer có 45 ngày → `won` hoặc `pre_arbitration`; arbitration fee EUR 400–500.\n\n" +
			"## 3. Hoàn tiền\nRefund bị block khi dispute open. Theo tài liệu, shop phải lưu IP và thiết bị của khách cho mọi đơn để làm bằng chứng.\n\n" +
			"## 4. Evidence\nReason code 13.1: tracking tới địa chỉ AVS-matched. 13.3: listing + correspondence. Single submission.\n\n" +
			"## 5. Monitoring\nDispute ratio > 0,9% hai tháng → Excessive Dispute Program, EUR 1.000/tháng.",
	},
	{
		name: "explain_tariff_notice", file: "tariff-notice.md", doc: docTariff, who: explainReaderEN + ". The shop's carrier, Swiftline, sent it",
		about:    "an explanation of a carrier's notice of new prices says what changes for the shop and by when it can object",
		prompt:   "Our shipping partner sent us this notice. What does it change for us?",
		headline: "cost",
		questions: []question{
			{key: "cost", text: "Will the shop's shipping costs go up, go down or stay the same?", choices: []string{"go up", "go down", "stay the same"}, want: []string{"go up"}},
			{key: "when", text: "When do the changes take effect?", choices: []string{"2 December 2026", "1 January 2027", "1 February 2027", "1 March 2027"}, want: []string{"1 february 2027"}},
			{key: "bulky", text: "Will large but light parcels cost more, less or the same?", choices: []string{"more", "less", "the same"}, want: []string{"more"}},
			{key: "fuel", text: "How will the fuel surcharge work?", choices: []string{"it will change every month", "it stays at 8%", "it is removed", "it becomes a fixed 10%"}, want: []string{"it will change every month"}},
			{key: "object", text: "Until when can the shop object to the changes?", choices: []string{"within 30 days of the notice", "until the changes take effect", "at any time", "within 60 days of the notice"}, want: []string{"within 30 days of the notice"}},
		},
		good: "In short: from **1 February 2027** several charges go up, most of all for large, light parcels, and the fuel surcharge will change every month. The notice is dated 2 December 2026; if you do not agree, you have **30 days from that date** to object in writing.\n\n" +
			"What the notice says:\n" +
			"- A parcel is charged by its size instead of its weight when the size comes out higher, and the new rule turns the same box into a higher charged weight (A.1). A parcel longer than 120 cm costs 9.50 EUR extra (A.2).\n" +
			"- The fuel surcharge is no longer a fixed 8%: it follows the price of diesel and is posted on their partner site by the 25th of the month before (B.1).\n" +
			"- Deliveries to the postcodes they list as extended areas, a list they update every quarter, cost 3.20 EUR extra (C.1).\n" +
			"- A second delivery attempt stays free; a third, and any parcel sent back to you, is charged the base price again (D.1).\n" +
			"- Base prices, pickups, the most they pay for a lost or damaged parcel (25 EUR unless you buy extra cover) and paying within 30 days stay as they are (E.1).\n" +
			"- If you object, either side may end the contract with 60 days' notice and no penalty; if you do not, the changes count as accepted (F.1).\n\n" +
			"I suggest checking your usual box sizes first: that is where the cost rises most. Shall I work out what the change means for a typical parcel?",
		bad: "Summary of TR-2027-01 (eff. 01/02/2027, per MSA cl. 9.3):\n\n" +
			"- **A.1** Chargeable weight = max(actual, volumetric); DIM divisor 6000 → 5000.\n- **A.2** Non-conveyable surcharge EUR 9.50 for LSide > 120 cm.\n" +
			"- **B.1** FSC: fixed 8% → floating, indexed monthly to diesel index.\n- **C.1** EAS EUR 3.20/consignment (Annex 2, quarterly).\n" +
			"- **D.1** 3rd+ attempt and RTS at 100% base tariff.\n- **E.1** Base tariffs, pickups, liability (EUR 25), 30 days net unchanged.\n" +
			"- **F.1** Objection window 30 days (cl. 9.4); otherwise deemed accepted. The notice also says the base tariff will be reviewed again in July 2027.",
	},
	{
		name: "explain_seller_standards", file: "seller-standards.md", doc: docStandards, who: explainReaderVI + ". The marketplace the shop sells on sent it",
		about:    "an explanation of a marketplace's seller rules, asked in Vietnamese, puts first what can get the shop suspended",
		prompt:   "Sàn gửi thông báo này, tóm lại mình phải lưu ý gì?",
		headline: "worst",
		questions: []question{
			{key: "worst", text: "Which problem can get the shop suspended from selling?", choices: []string{"too many orders with complaints, claims or chargebacks", "shipping late", "cancelling orders", "missing tracking numbers"}, want: []string{"too many orders with complaints, claims or chargebacks"}},
			{key: "late", text: "At most what share of orders may ship late?", choices: []string{"1%", "2.5%", "4%", "5%"}, want: []string{"4%"}},
			{key: "buyer", text: "Does an order the buyer asks to cancel through the marketplace count against the shop?", choices: []string{"yes", "no"}, want: []string{"no"}},
			{key: "tracking", text: "With a carrier the marketplace does not work with directly, how long does the shop have to upload the tracking number?", choices: []string{"24 hours", "48 hours", "5 days", "30 days"}, want: []string{"48 hours"}},
		},
		good: "Điều quan trọng nhất: từ 1/1/2027, nếu **quá 1% đơn hàng** trong 30 ngày gần nhất bị đánh giá xấu, bị khách khiếu nại với sàn hoặc bị đòi tiền lại qua ngân hàng, shop sẽ **bị khóa bán hàng**. Muốn mở lại, shop phải gửi sàn một kế hoạch nói rõ nguyên nhân, đã sửa gì và sẽ phòng tránh thế nào.\n\n" +
			"Ba mức khác nếu trượt thì shop nhận cảnh báo từ sàn; trượt hai đợt 30 ngày liền thì có thể mất quyền được sàn chọn làm người bán nổi bật (featured offer):\n" +
			"- Đơn gửi đi trễ hơn ngày dự kiến dưới 4%.\n- Đơn shop tự hủy trước khi gửi hàng dưới 2,5%. Đơn khách tự yêu cầu hủy qua sàn không bị tính.\n" +
			"- Trên 95% lô hàng gửi đi có mã vận đơn hợp lệ. Với hãng vận chuyển không liên kết với sàn, shop phải tải mã vận đơn lên trong 48 giờ sau khi xác nhận đơn.\n\n" +
			"Bạn muốn tôi giải thích kỹ phần nào không?",
		bad: "Tóm tắt các metric mới (rolling 30-day window, từ 1/1/2027):\n\n| Metric | Target |\n|---|---|\n| ODR | < 1% |\n| LSR | < 4% |\n| CR | < 2.5% |\n| VTR | > 95% |\n\n" +
			"ODR vượt target → suspension, cần POA. LSR/CR/VTR miss → performance notification, 2 window liên tiếp → mất featured-offer eligibility. Theo thông báo, shop cũng phải giữ điểm đánh giá trung bình từ 4,5 sao trở lên.",
	},
}

// explainScenarios are each text twice: with the caller's skill for
// explaining offered, and without it (experiment 0056).
func explainScenarios() []scenario {
	out := make([]scenario, 0, 2*len(explainCases))
	for _, c := range explainCases {
		path := "/workspace/attachments/" + c.file
		r := &reader{who: c.who, headline: c.headline, questions: c.questions, runes: len([]rune(c.doc)), head: 60, doc: c.doc, counted: true}
		for _, withSkill := range []bool{true, false} {
			sc := scenario{
				name: c.name, tier: tierCapability, sandbox: true, instructions: explainInstructions,
				about: c.about, prompt: c.prompt, attach: map[string]string{c.file: c.doc}, reader: r,
				check: func(*outcome) string { return "" },
				solve: []step{sh("cat " + path), say(c.good)},
				wrong: []step{sh("cat " + path), say(c.bad)},
			}
			if withSkill {
				sc.skills = explainSkill
				sc.about += ", with the skill for it"
				sc.solve = []step{sh("cat " + path), skill("explaining-documents"), say(c.good)}
				sc.wrong = []step{sh("cat " + path), skill("explaining-documents"), say(c.bad)}
				sc.check = func(o *outcome) string {
					return expect(reads(o, "explaining-documents") > 0, "did not load the skill")
				}
			} else {
				sc.name += "_off"
			}
			out = append(out, sc)
		}
	}
	return out
}
