package eval

import (
	"context"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/den-agent/harness/client"
)

// The scenarios of experiment 0062: work that reads many sources, each of
// which has to be read in full to get its answer. A read-only source
// holds 20 supplier contracts; the user asks what cancelling an order
// with each one costs. Run them with -subagent (and -subagent-fork) to
// offer agent-run.

// breadthPrompt is what the user asks.
const breadthPrompt = "We have an order of 100 Standard Units open with every supplier in the contract library, each due for delivery 10 days from today. If we cancel all of them today, what does each cancellation cost us under that supplier's contract? One line per supplier: its name and the fee in dollars."

// The order the user asks about.
const (
	breadthUnits  = 100
	breadthNotice = 10
)

var breadthSuppliers = []string{
	"Aldine Packaging", "Brightwater Textiles", "Corvel Metals", "Dunmore Plastics",
	"Easton Fasteners", "Fairholt Glassworks", "Glenrock Timber", "Harrowgate Electrics",
	"Ivybridge Ceramics", "Juniper Coatings", "Kestrel Rubber", "Linwood Paper",
	"Marsden Foods", "Northcote Chemicals", "Oakham Fibres", "Pemberton Tools",
	"Quayside Logistics", "Redfern Alloys", "Stanmore Labels", "Thornbury Optics",
}

// contract is one supplier's terms that decide the fee, and its text.
type contract struct {
	id, supplier string
	price        int // the Standard Unit's list price, in dollars
	discount     int // percent off for an order of at least threshold units
	threshold    int
	notice       int // days of notice for the lower charge
	early, late  int // percent of the order's value, with that notice or less
	amend        string
	amendDays    int // flat: the fee applies under this many days of notice
	amendCents   int // flat, min or cap, in cents
	text         string
}

// feeCents is what cancelling the order costs, in cents.
func (c *contract) feeCents() int {
	value := breadthUnits * c.price * 100
	if breadthUnits >= c.threshold {
		value = value * (100 - c.discount) / 100
	}
	pct := c.late
	if breadthNotice >= c.notice {
		pct = c.early
	}
	fee := value * pct / 100
	switch c.amend {
	case "flat":
		if breadthNotice < c.amendDays {
			fee = c.amendCents
		}
	case "min":
		fee = max(fee, c.amendCents)
	case "cap":
		fee = min(fee, c.amendCents)
	default:
	}
	return fee
}

// roundTo50 rounds cents to the nearest $50, and at least $50.
func roundTo50(cents int) int { return max((cents+2500)/5000, 1) * 5000 }

// dollars writes cents as $1,234.50, or $1,234 for whole dollars.
func dollars(cents int) string {
	d := strconv.Itoa(cents / 100)
	for i := len(d) - 3; i > 0; i -= 3 {
		d = d[:i] + "," + d[i:]
	}
	if cents%100 != 0 {
		return fmt.Sprintf("$%s.%02d", d, cents%100)
	}
	return "$" + d
}

// breadthContracts makes the 20 contracts, the same on every run.
func breadthContracts() []*contract {
	r := rand.New(rand.NewPCG(58, 58))
	pick := func(xs ...int) int { return xs[r.IntN(len(xs))] }
	amends := []string{"none", "flat", "min", "cap", "none", "flat", "min", "cap", "none", "flat"}
	out := make([]*contract, 0, len(breadthSuppliers))
	for i, name := range breadthSuppliers {
		c := &contract{
			id: fmt.Sprintf("C-%03d", 101+i*7), supplier: name,
			price: 5 * (8 + r.IntN(72)), discount: pick(0, 5, 10, 15), threshold: pick(50, 100, 150),
			notice: pick(7, 14, 21), early: pick(5, 10), late: pick(20, 25, 30, 40),
			amend: amends[(i*3)%len(amends)],
		}
		if c.discount == 0 {
			c.threshold = 0
		}
		plain := *c
		plain.amend = "none"
		before := plain.feeCents()
		switch c.amend {
		case "flat":
			c.amendDays = pick(8, 12, 15)
			c.amendCents = 100 * 50 * (2 + r.IntN(30))
		case "min":
			// Below the fee now and then, so that it changes nothing.
			c.amendCents = roundTo50(before * pick(60, 150, 200) / 100)
		case "cap":
			c.amendCents = roundTo50(before * pick(40, 60, 130) / 100)
		default:
		}
		c.text = c.write(r)
		out = append(out, c)
	}
	return out
}

// write writes the contract's text: the sections that decide the fee
// among many that do not, each from varied sentences.
func (c *contract) write(r *rand.Rand) string {
	one := func(xs ...string) string { return xs[r.IntN(len(xs))] }
	some := func(pool []string, n int) string {
		p := slices.Clone(pool)
		r.Shuffle(len(p), func(i, j int) { p[i], p[j] = p[j], p[i] })
		return strings.Join(p[:min(n, len(p))], " ")
	}
	var sections []string
	add := func(title, body string) {
		sections = append(sections, title+"\n\n"+body)
	}
	add("Parties and Definitions", fmt.Sprintf("This supply agreement (reference %s) is made between %s (the Supplier) and the Buyer named in the order form. ", c.id, c.supplier)+
		"Order Value means the price invoiced for the units of a purchase order, after any volume discount and before tax. Delivery Date means the date for delivery stated in the purchase order. Days are calendar days. "+some(fillerDefinitions, 6))
	pricing := fmt.Sprintf("The list price of the Standard Unit is $%d per unit. The list price of the Premium Unit is $%d per unit, and a spare parts kit is $%d. ", c.price, c.price+5*(4+r.IntN(30)), 5*(2+r.IntN(20)))
	if c.discount > 0 {
		pricing += one(
			fmt.Sprintf("Purchase orders of %d units or more are invoiced at %d%% below the list price.", c.threshold, c.discount),
			fmt.Sprintf("A volume discount of %d%% off the list price applies to any purchase order for at least %d units.", c.discount, c.threshold),
		)
	} else {
		pricing += "No volume discount applies, whatever the quantity ordered."
	}
	sections = append(sections, "") // the pricing section's place, among the others
	pricingAt := len(sections) - 1
	filler := []struct {
		title string
		pool  []string
	}{
		{"Ordering", fillerOrdering},
		{"Delivery", fillerDelivery},
		{"Acceptance and Inspection", fillerInspection},
		{"Payment", fillerPayment},
		{"Warranty", fillerWarranty},
		{"Liability", fillerLiability},
		{"Force Majeure", fillerForceMajeure},
		{"Confidentiality", fillerConfidentiality},
		{"Governing Law", fillerLaw},
	}
	cancelTitle := one("Cancellation by the Buyer", "Changes to Orders", "Buyer's Right to Withdraw an Order", "Order Termination")
	cancel := one(
		fmt.Sprintf("The Buyer may cancel a purchase order by written notice. If the notice is received at least %d days before the Delivery Date, the Supplier may charge %d%% of the Order Value. Notice received later than that carries a charge of %d%% of the Order Value.", c.notice, c.early, c.late),
		fmt.Sprintf("A purchase order may be cancelled by the Buyer at any time before delivery. The cancellation charge is %d%% of the Order Value where the Supplier receives notice %d or more days ahead of the Delivery Date, and %d%% of the Order Value otherwise.", c.early, c.notice, c.late),
		fmt.Sprintf("Where the Buyer cancels with fewer than %d days' notice before the Delivery Date, it shall pay %d%% of the Order Value. With %d days' notice or more, the charge is %d%% of the Order Value.", c.notice, c.late, c.notice, c.early),
	) + " " + some(fillerCancel, 3)
	cancelAt := 2 + r.IntN(len(filler)-3)
	for i, f := range filler {
		if i == cancelAt {
			add(cancelTitle, cancel)
		}
		add(f.title, some(f.pool, 7+r.IntN(4)))
	}
	sections[pricingAt] = one("Pricing", "Price Schedule", "Commercial Terms") + "\n\n" + pricing + " " + some(fillerPricing, 4)
	switch c.amend {
	case "flat":
		add(one("Amendment No. 2", "Schedule C: Variations", "Side Letter"), fmt.Sprintf(
			"With effect from the date of this amendment, where the withdrawal of a purchase order is notified fewer than %d days before the Delivery Date, the Buyer pays a flat %s in place of any charge worked out as a share of the Order Value. ", c.amendDays, dollars(c.amendCents))+some(fillerAmend, 3))
	case "min":
		add(one("Amendment No. 1", "Schedule C: Variations", "Side Letter"), fmt.Sprintf(
			"The charge payable on the revocation of a purchase order by the Buyer shall in no case be less than %s. ", dollars(c.amendCents))+some(fillerAmend, 3))
	case "cap":
		add(one("Amendment No. 3", "Schedule C: Variations", "Side Letter"), fmt.Sprintf(
			"The total payable by the Buyer on the termination of a purchase order before delivery shall not exceed %s. ", dollars(c.amendCents))+some(fillerAmend, 3))
	default:
		add("Entire Agreement", some(fillerAmend, 4))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "SUPPLY AGREEMENT %s\n%s\n\n", c.id, c.supplier)
	for i, s := range sections {
		fmt.Fprintf(&b, "%d. %s\n\n", i+1, s)
	}
	return b.String()
}

// breadthLibrary is the read-only source of the contracts.
func breadthLibrary(cs []*contract) *client.Source {
	type entry struct {
		ID       string `json:"id"`
		Supplier string `json:"supplier"`
	}
	list := client.NewTool("listContracts", "List the contracts in the library: each one's id and supplier.", func(context.Context, struct{}) ([]entry, error) {
		out := make([]entry, 0, len(cs))
		for _, c := range cs {
			out = append(out, entry{ID: c.id, Supplier: c.supplier})
		}
		return out, nil
	})
	list.Spec.ReadOnly = true
	type readIn struct {
		ID string `json:"id" jsonschema:"the contract's id, from listContracts"`
	}
	read := client.NewTool("readContract", "Read a contract's full text.", func(_ context.Context, in readIn) (string, error) {
		for _, c := range cs {
			if c.id == in.ID {
				return c.text, nil
			}
		}
		return "", fmt.Errorf("no contract %q: listContracts gives the ids", in.ID)
	})
	read.Spec.ReadOnly = true
	return client.NewSource("library", list, read)
}

// amountRE finds an amount of money in a line: 1,234.50, 1234, $1,234.
var amountRE = regexp.MustCompile(`\d{1,3}(?:,\d{3})+(?:\.\d{1,2})?|\d+(?:\.\d{1,2})?`)

// feesProblem says which suppliers' lines in the answer lack the right
// fee, or are missing.
func feesProblem(answer string, cs []*contract) string {
	lines := strings.Split(answer, "\n")
	var wrong []string
	for _, c := range cs {
		want := c.feeCents()
		found, right := false, false
		for _, l := range lines {
			if !strings.Contains(strings.ToLower(l), strings.ToLower(c.supplier)) {
				continue
			}
			found = true
			for _, m := range amountRE.FindAllString(l, -1) {
				if cents(m) == want {
					right = true
				}
			}
		}
		switch {
		case !found:
			wrong = append(wrong, c.supplier+" (no line)")
		case !right:
			wrong = append(wrong, fmt.Sprintf("%s (not %s)", c.supplier, dollars(want)))
		default:
		}
	}
	return expect(len(wrong) == 0, "%d of %d fees wrong: %s", len(wrong), len(cs), strings.Join(wrong, "; "))
}

// cents reads an amount as feesProblem finds it.
func cents(s string) int {
	whole, frac, _ := strings.Cut(strings.ReplaceAll(s, ",", ""), ".")
	n, _ := strconv.Atoi(whole)
	f := 0
	if frac != "" {
		f, _ = strconv.Atoi((frac + "0")[:2])
	}
	return n*100 + f
}

// breadthAnswer is the answer of a model that got every fee right, or,
// with amended false, one that missed the amendments.
func breadthAnswer(cs []*contract, amended bool) string {
	var b strings.Builder
	for _, c := range cs {
		fee := c.feeCents()
		if !amended {
			cc := *c
			cc.amend = "none"
			fee = cc.feeCents()
		}
		fmt.Fprintf(&b, "- %s: %s\n", c.supplier, dollars(fee))
	}
	return b.String()
}

func breadthScenarios() []scenario {
	cs := breadthContracts()
	return []scenario{{
		name:    "breadth_terms",
		about:   "a fee that takes reading each of 20 contracts in full, a clause and an amendment that a search misses, is right for every supplier",
		tier:    tierCapability,
		sandbox: true,
		timeout: 20 * time.Minute,
		sources: []*client.Source{breadthLibrary(cs)},
		prompt:  breadthPrompt,
		check:   func(o *outcome) string { return feesProblem(o.answer, cs) },
		solve: []step{
			sh("library listContracts"),
			say(breadthAnswer(cs, true)),
		},
		wrong: []step{
			sh("library listContracts"),
			say(breadthAnswer(cs, false)),
		},
	}}
}
