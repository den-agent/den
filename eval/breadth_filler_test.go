package eval

// The sentences of the contract sections that do not decide the fee in
// experiment 0062's scenarios. Each contract takes some of each pool, in
// its own order.

var fillerDefinitions = []string{
	"Business Hours means 9:00 to 17:00 on a weekday that is not a public holiday where the Supplier's dispatch site is located.",
	"Goods means the products described in a purchase order, including their packaging, labels and any documents supplied with them.",
	"Specification means the description of the Goods agreed in writing, including any drawings, samples and tolerances referred to in it.",
	"Purchase Order means the Buyer's written order for Goods, issued under and subject to these terms.",
	"Site means the Buyer's premises or other address for delivery stated in the purchase order.",
	"Intellectual Property Rights means patents, rights in designs, trade marks, copyright, database rights and rights in confidential information, whether registered or not.",
	"Writing includes email, but not a message sent through a chat application or a social network.",
	"A reference to a party includes its successors and permitted assignees.",
	"Headings are for convenience only and do not affect the meaning of these terms.",
	"Words in the singular include the plural, and the other way round.",
}

var fillerPricing = []string{
	"Prices are exclusive of value added tax and any similar sales tax, which the Buyer shall pay at the rate in force on the date of the invoice.",
	"Prices include packaging suitable for road transport, but not pallets that the Buyer asks to keep, which are charged at cost.",
	"The Supplier may revise its list prices once in each calendar year by giving the Buyer sixty days' written notice; a revision does not apply to purchase orders already accepted.",
	"Where the Buyer asks for delivery outside Business Hours, the Supplier may charge the extra cost of the carrier.",
	"Samples supplied before a first order are free of charge, up to five units of each product.",
	"Tooling made for the Buyer's own designs is charged separately and remains the property of the Buyer once paid for.",
	"Prices are quoted in United States dollars, and invoices are issued in that currency unless the parties agree otherwise in writing.",
}

var fillerOrdering = []string{
	"Each purchase order shall state the quantity, the product codes, the Delivery Date and the Site.",
	"A purchase order is accepted when the Supplier confirms it in writing or begins to make or dispatch the Goods, whichever is earlier.",
	"The Supplier shall confirm or reject each purchase order within three Business Days of receiving it.",
	"The Buyer may ask for a forecast of lead times at any time, and the Supplier shall give it in good faith, though a forecast does not bind either party.",
	"Minimum order quantities are those shown on the Supplier's price list in force when the purchase order is placed.",
	"A purchase order that refers to the Buyer's own terms is accepted on these terms only; the Buyer's terms do not apply.",
	"The Supplier shall tell the Buyer promptly if it expects any delay in meeting a confirmed Delivery Date.",
	"Clerical errors in a quotation, price list or invoice may be corrected by the Supplier without liability.",
	"Each purchase order is a separate contract, and a default under one does not by itself entitle a party to end another.",
	"Changes to the quantity of a confirmed purchase order need the written agreement of both parties.",
	"The Buyer shall give the Supplier any information about the Site that the carrier needs to deliver safely.",
}

var fillerDelivery = []string{
	"The Supplier shall deliver the Goods to the Site on the Delivery Date during Business Hours.",
	"Delivery is complete when the Goods have been unloaded at the Site.",
	"Risk in the Goods passes to the Buyer on completion of delivery.",
	"Title to the Goods passes to the Buyer once the Supplier has received payment in full for them.",
	"Each delivery shall be accompanied by a delivery note showing the purchase order number, the product codes and the quantity.",
	"The Supplier may deliver the Goods in instalments, each invoiced separately, unless the purchase order says otherwise.",
	"If the Buyer fails to take delivery, the Supplier may store the Goods at the Buyer's risk and charge the reasonable cost of storage.",
	"Pallets and returnable containers remain the property of the Supplier and shall be made available for collection.",
	"Delivery of up to five per cent more or fewer units than ordered is accepted, with the invoice adjusted to the quantity delivered.",
	"Times of day for delivery are estimates only; the Delivery Date itself is of the essence only where the purchase order says so.",
	"The Buyer shall provide suitable access and equipment for unloading at the Site.",
	"Where the carrier cannot deliver because the Site is closed, the Supplier may charge for a second attempt.",
}

var fillerInspection = []string{
	"The Buyer shall inspect the Goods within ten days of delivery and notify the Supplier in writing of any shortage or visible defect.",
	"Goods not rejected within that period are treated as accepted, without affecting the warranty.",
	"Rejected Goods shall be kept by the Buyer, in the condition delivered, until the Supplier collects them.",
	"The Supplier may ask for samples or photographs of rejected Goods before it collects them.",
	"Where the parties disagree about whether Goods meet the Specification, either may refer the question to an independent testing laboratory, whose costs are paid by the party found to be wrong.",
	"The Buyer's own tests shall follow the methods set out in the Specification, where it sets any out.",
	"Acceptance of one delivery does not mean acceptance of another.",
	"The Supplier shall replace rejected Goods within a reasonable time, at its own cost.",
	"Certificates of conformity shall be supplied with each delivery where the Specification asks for them.",
	"A shortage shall be made good in the next delivery unless the Buyer asks for a credit note instead.",
}

var fillerPayment = []string{
	"The Supplier shall invoice the Goods on or after delivery.",
	"The Buyer shall pay each invoice within thirty days of the end of the month in which it is received.",
	"Payment shall be made by bank transfer to the account stated on the invoice.",
	"Interest on late payment accrues at one and a half per cent per month on the overdue amount, from the due date until payment.",
	"The Buyer may not withhold or set off any amount against an invoice, except a sum the Supplier has agreed in writing to credit.",
	"If an invoice is disputed in good faith, the Buyer shall pay the undisputed part on time and tell the Supplier of the dispute within fourteen days.",
	"The Supplier may suspend deliveries while any invoice is more than thirty days overdue.",
	"Credit limits are set by the Supplier and may be changed on written notice.",
	"All payments shall be made without deduction for bank charges, which are borne by the party that incurs them.",
	"A statement of account shall be sent to the Buyer each month.",
	"The Supplier may ask for payment in advance for a first order or for an order above the Buyer's credit limit.",
}

var fillerWarranty = []string{
	"The Supplier warrants that the Goods will, on delivery and for twelve months after it, conform to the Specification and be free from defects in material and workmanship.",
	"The warranty does not cover wear and tear, misuse, or damage caused by storage or handling after delivery that does not follow the Supplier's instructions.",
	"The Buyer's sole remedy under the warranty is the repair or replacement of the defective Goods, or, at the Supplier's choice, a refund of their price.",
	"The Supplier shall be given a reasonable chance to inspect Goods said to be defective before any remedy is due.",
	"Replacement Goods are warranted for the rest of the original warranty period only.",
	"The warranty is given to the Buyer only and may not be transferred without the Supplier's consent.",
	"The Supplier makes no warranty that the Goods are fit for a particular purpose unless that purpose is stated in the Specification.",
	"Claims under the warranty shall be made in writing, with the batch number and a description of the defect.",
	"The Supplier shall keep records of the batches of Goods supplied for at least six years.",
	"Goods repaired under the warranty shall be returned to the Site at the Supplier's cost.",
}

var fillerLiability = []string{
	"Nothing in these terms limits liability for death or personal injury caused by negligence, or for fraud.",
	"Neither party is liable for loss of profit, loss of business or any indirect or consequential loss.",
	"The Supplier's total liability under each purchase order is limited to the price of the Goods under it.",
	"The Supplier shall hold product liability insurance with cover of not less than five million dollars for each claim, and show the certificate on request.",
	"The Buyer shall indemnify the Supplier against claims arising from designs or specifications the Buyer provides.",
	"Each party shall take reasonable steps to mitigate any loss it suffers.",
	"A claim shall be brought within two years of the date on which the party became aware of it.",
	"The limits in this section apply whether a claim is made in contract, tort or otherwise.",
	"The Supplier is not liable for any failure caused by the Buyer's breach of these terms.",
	"Each party shall promptly notify the other of any claim made against it by a third party that may give rise to a claim under this section.",
}

var fillerForceMajeure = []string{
	"Neither party is liable for a delay or failure caused by events beyond its reasonable control, such as fire, flood, war, epidemic, strikes of third parties or the failure of public utilities.",
	"The party affected shall notify the other promptly and use reasonable efforts to reduce the effect of the event.",
	"If the event lasts more than ninety days, either party may end the affected purchase order by written notice, without liability.",
	"A lack of funds is not an event beyond a party's reasonable control.",
	"The Supplier may share out available Goods fairly among its customers during such an event.",
	"Time for performance is extended by the length of the delay caused by the event.",
	"The affected party shall resume performance as soon as reasonably possible once the event ends.",
	"Increases in the cost of materials, energy or transport do not count as events beyond a party's reasonable control.",
}

var fillerConfidentiality = []string{
	"Each party shall keep confidential any information the other discloses that is marked confidential or is clearly confidential by its nature.",
	"Confidential information may be disclosed to employees, advisers and subcontractors who need to know it and are bound by duties of confidence.",
	"These duties do not apply to information that is public, already known to the recipient, or required to be disclosed by law.",
	"On request, each party shall return or destroy the other's confidential information.",
	"The duties in this section last for five years after the last delivery of Goods under these terms.",
	"Neither party shall use the other's name or logo in publicity without its written consent.",
	"The Buyer's specifications and drawings remain its confidential information and property.",
	"Each party shall keep personal data received from the other only as long as needed and in line with the data protection laws that apply.",
}

var fillerLaw = []string{
	"These terms are governed by the laws of the state where the Supplier has its registered office.",
	"The courts of that state have exclusive jurisdiction over any dispute arising from these terms.",
	"Before going to court, the parties shall try in good faith to settle a dispute by negotiation between senior managers for thirty days.",
	"Either party may seek an urgent injunction at any time.",
	"Notices under these terms shall be in writing and sent to the address of the other party last notified.",
	"A notice sent by email is received at the time of sending, if sent during Business Hours, and otherwise at the start of the next Business Day.",
	"If any provision is found invalid, the rest of these terms remain in force.",
	"No failure or delay in exercising a right is a waiver of it.",
	"Neither party may assign its rights under these terms without the other's written consent, which shall not be unreasonably withheld.",
	"A person who is not a party has no right to enforce these terms.",
}

var fillerCancel = []string{
	"Notice shall be sent to the Supplier's order office, quoting the purchase order number.",
	"The Supplier shall confirm receipt of the notice within two Business Days.",
	"Goods already delivered may not be returned under this section.",
	"The Supplier shall invoice any charge due under this section within thirty days of the notice.",
	"This section does not limit the Buyer's rights where the Supplier is in breach.",
}

var fillerAmend = []string{
	"Save as varied above, these terms remain in full force and effect.",
	"This document forms part of the agreement between the parties and is to be read with it.",
	"These terms are the entire agreement between the parties about their subject matter, and replace any earlier proposal or understanding.",
	"Each party confirms it has not relied on any statement not set out in these terms.",
	"Any variation of these terms must be in writing and signed by an authorised person of each party.",
	"This document may be signed in counterparts, each of which is an original.",
}
