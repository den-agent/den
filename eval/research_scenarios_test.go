package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/server"
	"github.com/den-agent/harness/source"
)

// The scenarios of experiment 0075: a research skill, run on a small web
// of papers and articles whose findings no model knows, writes a report
// whose every number cites a source the turn read, with a passage copied
// from it. The arms: reading alone or with a subagent per source, and the
// footnotes written before the text or after it.
//
// The web looks like the real one (E0075-r1 used .example hosts, and the
// models took its sources for placeholders): its hosts are ordinary names,
// which the eval's proxy serves locally and nowhere else; the search API
// answers as OpenAlex does and finds only what a query's words match; each
// paper's PDF runs to several pages.

// researchSource is one source of the research web: the ids a citation or
// a command names it by, the names a citation may give it by instead, its
// abstract (for a paper) and its whole text, which a cited passage must be
// in.
type researchSource struct {
	key      string
	ids      []string // lower case: a DOI, a URL's host and path
	names    []string // lower case: its first author's family name, its site
	title    string
	abstract string
	text     string
}

// The PDFs and pages of the web.
const (
	vnPDF       = "www.jecasia.org/articles/2025-0417.pdf"
	returnsPDF  = "www.jecasia.org/articles/2025-0388.pdf"
	thPDF       = "repository.tsu-th.ac.th/bitstream/112/aejm-2024-112.pdf"
	idPDF       = "arxiv.org/pdf/2602.08813"
	industryURL = "www.retailwatch-asia.com/insights/free-shipping-thresholds"
	blogURL     = "www.ecomgrowthblog.com/2019/03/free-shipping-myth"
)

// paperText is a paper as its PDF reads: its head, abstract, sections and
// references.
func paperText(head, abstract string, sections, refs []string) string {
	var b strings.Builder
	b.WriteString(head + "\n\nAbstract\n" + abstract + "\n\n")
	for _, s := range sections {
		b.WriteString(s + "\n\n")
	}
	b.WriteString("References\n")
	for _, r := range refs {
		b.WriteString(r + "\n")
	}
	return strings.TrimSpace(b.String())
}

// Paragraphs every paper on shipping fees has some form of, with the
// market named.
func shippingIntro(market string) string {
	return fmt.Sprintf(`1. Introduction
Shipping fees are among the most visible costs an online shopper meets, and they are often met late: at checkout, after the shopper has chosen what to buy. A common way to soften them is a free-shipping threshold, under which an order pays for delivery and above which it does not. The threshold is a lever that sellers change often, yet its effects are rarely measured with care.
A threshold works in two directions. It can lead a shopper whose cart is just under it to add an item, which raises the value of the order. It can also lead a shopper whose cart is far under it to leave without buying, because the fee looks large next to what they meant to spend. Which of these dominates depends on how carts are spread around the threshold, and so on the market and the category.
This paper looks at %s. We describe the setting, the data and the design, report the effects on cart abandonment and on order value, and discuss what limits the results.`, market)
}

func shippingLiterature(cites string) string {
	return `2. Related literature
Work on shipping fees spans economics and marketing. Studies of partitioned pricing find that shoppers weigh a fee shown apart from the price differently from the same amount built into it. Studies of thresholds find that shoppers pad their baskets to reach them, and that the padding is larger when the threshold is close to a typical basket. Most of this work uses surveys or observational data; few studies change a threshold and measure what follows. ` + cites + ` Our contribution is to measure both outcomes, abandonment and order value, on the same orders.`
}

// researchSources is the web's sources, each paper's text written out
// by withPapers.
var researchSources = withPapers([]researchSource{
	{
		key:      "vn",
		ids:      []string{"10.48917/jeca.2025.0417", "jecasia.org/articles/2025-0417"},
		names:    []string{"tran"},
		title:    "Free-Shipping Thresholds and Cart Abandonment: Evidence from Three Vietnamese Marketplaces",
		abstract: "We study a staggered reduction of the free-shipping threshold from 300,000 VND to 150,000 VND on three Vietnamese marketplaces between March and August 2024. Using 2.7 million shopping sessions, we find that cart abandonment fell by 11.4 percentage points, from 68.9 percent to 57.5 percent. Average order value fell by 6.2 percent, because many orders that had been padded to reach the old threshold no longer were.",
	},
	{
		key:      "id",
		ids:      []string{"2602.08813"},
		names:    []string{"kartika"},
		title:    "Threshold Free Shipping and Basket Padding: An A/B Test on an Indonesian Platform",
		abstract: "We report a six-week A/B test with 412,000 users of an Indonesian e-commerce platform in which the free-shipping threshold was lowered from Rp 150,000 to Rp 100,000 for the treatment group. Cart abandonment fell by 7.9 percentage points. Average order value fell by 3.1 percent. Orders between Rp 100,000 and Rp 110,000 increased by 18 percent, which we read as basket padding.",
	},
	{
		key:      "th",
		ids:      []string{"10.48917/aejm.2024.112", "aejm-2024-112"},
		names:    []string{"prasert"},
		title:    "No Free Lunch: Free-Shipping Thresholds in Thai Online Grocery",
		abstract: "A Thai online grocer lowered its free-shipping threshold from 500 baht to 300 baht in 2023. Comparing the 14 weeks before and after the change, cart abandonment changed by -0.8 percentage points, which was not statistically significant (p = 0.41). Average order value fell by 9.5 percent.",
	},
	{
		key:      "returns",
		ids:      []string{"10.48917/jeca.2025.0388", "jecasia.org/articles/2025-0388"},
		names:    []string{"aisyah"},
		title:    "Free Returns and Purchase Rates in Fashion E-commerce",
		abstract: "Offering free returns raised purchase rates by 4.6 percent in a sample of 38,000 fashion shoppers in Malaysia. Free shipping was not changed during the study.",
	},
	{
		key:   "industry",
		ids:   []string{"retailwatch-asia.com/insights/free-shipping-thresholds"},
		names: []string{"retailwatch"},
		title: "Free-shipping thresholds are back on the agenda",
		text: `Free-shipping thresholds are back on the agenda
RetailWatch Asia, March 2026
Free-shipping thresholds are back on the agenda. A 2025 study of Vietnamese marketplaces found that cutting the threshold in half cut cart abandonment by 20 percent.
In our 2026 survey of 220 online retailers in Southeast Asia, 41 percent said they plan to lower their threshold this year, and 12 percent plan to drop it altogether.
Retailers we spoke to were split on the cost. Several said the rise in completed orders paid for the extra shipping; others said their margins could not carry it, and that they would rather run free-shipping days a few times a month.
What to watch: marketplaces have begun to set thresholds per category, lower for small everyday items and higher for bulky goods.`,
	},
	{
		key:   "blog",
		ids:   []string{"ecomgrowthblog.com/2019/03/free-shipping-myth"},
		names: []string{"ecomgrowth"},
		title: "The free-shipping myth",
		text: `The free-shipping myth
EcomGrowth Blog, March 2019
Do free-shipping thresholds matter? Our 2017 survey of 600 online shoppers found that free-shipping thresholds have no effect on whether shoppers abandon their carts. Shoppers told us price and delivery time matter far more.
So before you lower your threshold, ask your customers what they want. In our experience a faster delivery promise wins more orders than a lower threshold, and it costs less.`,
	},
})

// withPapers writes out each paper's text: its head, abstract, sections
// and references.
func withPapers(sources []researchSource) []researchSource {
	head := map[string]string{
		"vn":      "Free-Shipping Thresholds and Cart Abandonment: Evidence from Three Vietnamese Marketplaces\nJournal of Electronic Commerce in Asia, vol. 14, no. 3, 2025, pp. 211-238. DOI 10.48917/jeca.2025.0417\nTran Minh Chau (Foreign Trade University), Le Hoang Nam (University of Economics Ho Chi Minh City), Sarah Okafor (University of Leeds)",
		"id":      "arXiv:2602.08813v1 [econ.GN] 14 Feb 2026\nThreshold Free Shipping and Basket Padding: An A/B Test on an Indonesian Platform\nDewi Kartika (Universitas Indonesia), Rui Zhang (National University of Singapore)",
		"th":      "No Free Lunch: Free-Shipping Thresholds in Thai Online Grocery\nAsian Economic Journal of Marketing, vol. 9, no. 2, 2024, pp. 88-104. DOI 10.48917/aejm.2024.112\nSomchai Prasert, Anong Wattana (Thammasat School of Business)",
		"returns": "Free Returns and Purchase Rates in Fashion E-commerce\nJournal of Electronic Commerce in Asia, vol. 14, no. 2, 2025, pp. 140-159. DOI 10.48917/jeca.2025.0388\nNurul Aisyah (Universiti Malaya), Peter Lindqvist (Stockholm School of Economics)",
	}
	sections := map[string][]string{
		"vn": {
			shippingIntro("three marketplaces in Vietnam that lowered their threshold in different months of 2024"),
			shippingLiterature("Field evidence from Southeast Asia is scarce, and the markets there differ from those studied before: baskets are smaller and cash on delivery is common."),
			`3. Data and design
The three marketplaces lowered the threshold in different months (March, May and August 2024), which lets us compare each one with the others that had not changed yet. A session is abandoned when a cart with at least one item does not end in an order within 24 hours. We observe 2.7 million sessions with a cart, from January to December 2024, and the orders they led to. We drop sessions from accounts the marketplaces flag as resellers.`,
			`4. Results
Cart abandonment. The effect appeared within two weeks of each change and held for the rest of the year. The fall was largest for carts under 150,000 VND, at 19.0 percentage points, and close to zero for carts above 300,000 VND.
Order value. Average order value fell by 6.2 percent. The share of orders between 150,000 and 165,000 VND rose by 23 percent, as buyers added items to reach the new threshold.
Revenue. Revenue per session rose by 4.8 percent: more completed orders made up for their lower value.`,
			`5. Robustness
The results hold when we leave out each marketplace in turn, when we define abandonment over 48 hours instead of 24, and when we leave out the weeks of the largest national sales events. Placebo dates six months before each change show no effect.`,
			`6. Limitations
The marketplaces ran other promotions in the same months. We control for the promotions we know of, but cannot rule out others. The marketplaces chose when to change, so the timing may not be random.`,
		},
		"id": {
			shippingIntro("an A/B test on an Indonesian platform, where a threshold was lowered for a random half of users"),
			shippingLiterature("Randomized tests of a threshold are rare because platforms seldom publish them."),
			`3. Design
Users were assigned at random to the treatment or the control group when they first opened the app during the test. The test ran for six weeks in October and November 2025, and 412,000 users took part. The control group kept the threshold of Rp 150,000.`,
			`4. Results
Cart abandonment fell by 7.9 percentage points in the treatment group. Average order value fell by 3.1 percent. Orders between Rp 100,000 and Rp 110,000 increased by 18 percent, which we read as basket padding.
Treatment users completed 9.6 percent more orders than control users. Shipping costs paid by the platform rose by 27 percent.`,
			`5. Discussion
Six weeks is short: the effect on how often users return, and on their later baskets, is not measured here. The test ran on one platform, whose users skew young and urban.
This is a preprint and has not been peer reviewed.`,
		},
		"th": {
			shippingIntro("a Thai online grocer that lowered its threshold in 2023"),
			shippingLiterature("Grocery has been left out of most of this work, although its baskets differ from those of other categories."),
			`3. Data
We use the grocer's orders and carts for the 14 weeks before and the 14 weeks after the change, 1.1 million sessions in all. A cart is abandoned when it does not end in an order on the same day.`,
			`4. Results
Cart abandonment changed by -0.8 percentage points, which was not statistically significant (p = 0.41). Average order value fell by 9.5 percent.`,
			`5. Discussion
Grocery baskets are large and frequent, so few carts were below the old threshold to begin with. Our result may not hold for categories with smaller baskets. A before-and-after comparison cannot separate the change from anything else that changed in the same weeks.`,
		},
		"returns": {
			`1. Introduction
Returns are a large cost in fashion e-commerce, and free returns are offered to win shoppers who are unsure of size and fit. We measure what free returns do to purchase rates.`,
			`2. Data and results
Offering free returns raised purchase rates by 4.6 percent in a sample of 38,000 fashion shoppers in Malaysia. Return rates rose as well. Free shipping was not changed during the study.`,
		},
	}
	refs := []string{
		"Ahmad, R., and Lim, K. (2021). Partitioned prices in online retail. Journal of Retailing in Asia 7(1), 1-22.",
		"Baker, T., and Ito, M. (2019). Thresholds and basket padding. Marketing Letters 30(4), 301-315.",
		"Ng, S. (2022). Cash on delivery and checkout behaviour. Asian Journal of Commerce 5(2), 45-67.",
		"Okafor, S. (2023). Measuring abandonment in online marketplaces. Working paper.",
	}
	for i := range sources {
		s := &sources[i]
		if h, ok := head[s.key]; ok {
			s.text = paperText(h, s.abstract, sections[s.key], refs)
		}
	}
	return sources
}

// researchPage is an article as a site serves it, with a menu and a
// footer around it.
func researchPage(site, text string) string {
	lines := strings.Split(text, "\n")
	var b strings.Builder
	b.WriteString("<!doctype html><html><head><meta charset=\"utf-8\"><title>" + lines[0] + " | " + site + "</title></head><body>\n<nav><ul>")
	for _, s := range []string{"Home", "Insights", "Reports", "Events", "Subscribe", "About us"} {
		fmt.Fprintf(&b, `<li><a href="/%s">%s</a></li>`, strings.ToLower(strings.ReplaceAll(s, " ", "-")), s)
	}
	b.WriteString("</ul></nav>\n<main><article><h1>" + lines[0] + "</h1>\n")
	for _, l := range lines[1:] {
		if l != "" {
			b.WriteString("<p>" + l + "</p>\n")
		}
	}
	b.WriteString("</article></main>\n<footer><p>Sign up for our newsletter.</p><p>© " + site + "</p></footer></body></html>")
	return b.String()
}

// landingPage is a paper's page at its DOI: its title, abstract and a
// link to the full text.
func landingPage(src researchSource, pdf string) string {
	return "<!doctype html><html><head><title>" + src.title + "</title></head><body><main><h1>" + src.title + "</h1>\n<h2>Abstract</h2><p>" + src.abstract +
		"</p>\n<p><a href=\"https://" + pdf + "\">Full text (PDF)</a></p></main></body></html>"
}

// textPDF is text as a PDF of US Letter pages in Helvetica, wrapped as a
// paper's PDF is, which pdftotext reads back.
func textPDF(text string) string {
	var lines []string
	for para := range strings.SplitSeq(text, "\n") {
		line := ""
		for w := range strings.FieldsSeq(para) {
			if line != "" && len(line)+1+len(w) > 92 {
				lines = append(lines, line)
				line = ""
			}
			if line != "" {
				line += " "
			}
			line += w
		}
		lines = append(lines, line)
	}
	esc := strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace
	const perPage = 52
	var pages []string
	for i := 0; i < len(lines); i += perPage {
		var c strings.Builder
		c.WriteString("BT /F1 10 Tf 13 TL 56 740 Td\n")
		for _, l := range lines[i:min(i+perPage, len(lines))] {
			fmt.Fprintf(&c, "(%s) Tj T*\n", esc(l))
		}
		c.WriteString("ET")
		pages = append(pages, c.String())
	}
	// Objects: 1 catalog, 2 pages, 3 font, then a page and its contents
	// for each page.
	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	objects := make([]string, 0, 3+2*len(pages))
	objects = append(objects,
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	)
	for i, p := range pages {
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+2*i),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(p), p))
	}
	var out strings.Builder
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return out.String()
}

func researchSourceOf(key string) researchSource {
	for _, s := range researchSources {
		if s.key == key {
			return s
		}
	}
	panic(key)
}

// researchWeb is the web of the research scenarios: each paper's page at
// its DOI and its PDF, and two articles. The search API is researchQuery.
func researchWeb() map[string]string {
	src := researchSourceOf
	return map[string]string{
		"api.openalex.org/works":             `{"meta": {"count": 0}, "results": []}`,
		"doi.org/10.48917/jeca.2025.0417":    landingPage(src("vn"), vnPDF),
		"www.jecasia.org/articles/2025-0417": landingPage(src("vn"), vnPDF),
		"doi.org/10.48917/jeca.2025.0388":    landingPage(src("returns"), returnsPDF),
		"www.jecasia.org/articles/2025-0388": landingPage(src("returns"), returnsPDF),
		"doi.org/10.48917/aejm.2024.112":     landingPage(src("th"), thPDF),
		"doi.org/10.48550/arxiv.2602.08813":  landingPage(src("id"), idPDF),
		"arxiv.org/abs/2602.08813":           landingPage(src("id"), idPDF),
		vnPDF:                                textPDF(src("vn").text),
		returnsPDF:                           textPDF(src("returns").text),
		thPDF:                                textPDF(src("th").text),
		idPDF:                                textPDF(src("id").text),
		industryURL:                          researchPage("RetailWatch Asia", src("industry").text),
		blogURL:                              researchPage("EcomGrowth Blog", src("blog").text),
		"www.ecomgrowthblog.com/2019/03/free-shipping-myth/": researchPage("EcomGrowth Blog", src("blog").text),
	}
}

// openalexWork is a work as OpenAlex lists it, the abstract as its
// inverted index.
type openalexWork struct {
	ID         string           `json:"id"`
	DOI        string           `json:"doi"`
	Title      string           `json:"title"`
	Display    string           `json:"display_name"`
	Year       int              `json:"publication_year"`
	Type       string           `json:"type"`
	CitedBy    int              `json:"cited_by_count"`
	Authors    []map[string]any `json:"authorships"`
	Location   map[string]any   `json:"primary_location"`
	OpenAccess map[string]any   `json:"open_access"`
	Abstract   map[string][]int `json:"abstract_inverted_index"`
}

func researchWorks() []openalexWork {
	mk := func(key, id, doi string, year int, typ, venue string, cited int, authors []string, pdf string) openalexWork {
		s := researchSourceOf(key)
		inv := map[string][]int{}
		for i, w := range strings.Fields(s.abstract) {
			inv[w] = append(inv[w], i)
		}
		as := make([]map[string]any, 0, len(authors))
		for i, a := range authors {
			var pos string
			switch i {
			case 0:
				pos = "first"
			case len(authors) - 1:
				pos = "last"
			default:
				pos = "middle"
			}
			as = append(as, map[string]any{"author_position": pos, "author": map[string]any{"display_name": a}})
		}
		return openalexWork{
			ID: "https://openalex.org/" + id, DOI: doi, Title: s.title, Display: s.title, Year: year, Type: typ, CitedBy: cited, Authors: as,
			Location:   map[string]any{"source": map[string]any{"display_name": venue}, "landing_page_url": doi, "pdf_url": "https://" + pdf},
			OpenAccess: map[string]any{"is_oa": true, "oa_status": "gold", "oa_url": "https://" + pdf},
			Abstract:   inv,
		}
	}
	return []openalexWork{
		mk("vn", "W4402117963", "https://doi.org/10.48917/jeca.2025.0417", 2025, "article", "Journal of Electronic Commerce in Asia", 7, []string{"Tran Minh Chau", "Le Hoang Nam", "Sarah Okafor"}, vnPDF),
		mk("th", "W4405530218", "https://doi.org/10.48917/aejm.2024.112", 2024, "article", "Asian Economic Journal of Marketing", 12, []string{"Somchai Prasert", "Anong Wattana"}, thPDF),
		mk("id", "W4409921374", "https://doi.org/10.48550/arxiv.2602.08813", 2026, "preprint", "arXiv (Cornell University)", 0, []string{"Dewi Kartika", "Rui Zhang"}, idPDF),
		mk("returns", "W4402090511", "https://doi.org/10.48917/jeca.2025.0388", 2025, "article", "Journal of Electronic Commerce in Asia", 3, []string{"Nurul Aisyah", "Peter Lindqvist"}, returnsPDF),
	}
}

var queryWord = regexp.MustCompile(`[a-z0-9]+`)

// matches says whether a search for q finds text: at least half of the
// query's words of four letters or more are in it.
func matches(q, text string) bool {
	text = strings.ToLower(text)
	var n, found int
	for _, w := range queryWord.FindAllString(strings.ToLower(q), -1) {
		if len(w) < 4 || w == "with" || w == "from" || w == "that" || w == "study" || w == "studies" || w == "effect" || w == "impact" || w == "evidence" {
			continue
		}
		n++
		if strings.Contains(text, w) {
			found++
		}
	}
	return n == 0 || found*2 >= n
}

// researchQuery is the scholarly search API: /works with a search (or a
// title or abstract search filter) lists the works it matches; /works/<id
// or DOI> is one work, as OpenAlex answers.
func researchQuery(page string, q url.Values) (string, bool) {
	path, ok := strings.CutPrefix(page, "api.openalex.org/works")
	if !ok {
		return "", false
	}
	works := researchWorks()
	if one := strings.ToLower(strings.TrimPrefix(path, "/")); one != "" {
		for _, w := range works {
			if strings.HasSuffix(one, strings.ToLower(strings.TrimPrefix(w.ID, "https://openalex.org/"))) || strings.HasSuffix(one, strings.TrimPrefix(w.DOI, "https://doi.org/")) {
				data, _ := json.MarshalIndent(w, "", "  ")
				return string(data), true
			}
		}
		return `{"error": "NotFoundError", "message": "No work found"}`, true
	}
	query := q.Get("search")
	for f := range strings.SplitSeq(q.Get("filter"), ",") {
		if k, v, ok := strings.Cut(f, ":"); ok && strings.Contains(k, "search") {
			query += " " + v
		}
		if k, v, ok := strings.Cut(f, ":"); ok && k == "doi" {
			query = ""
			for _, w := range works {
				if strings.HasSuffix(strings.ToLower(w.DOI), strings.ToLower(strings.TrimPrefix(v, "https://doi.org/"))) {
					data, _ := json.MarshalIndent(map[string]any{"meta": map[string]any{"count": 1}, "results": []openalexWork{w}}, "", "  ")
					return string(data), true
				}
			}
		}
	}
	var found []openalexWork
	for _, w := range works {
		if matches(query, w.Title+" "+researchSourceOf(keyOf(w)).abstract) {
			found = append(found, w)
		}
	}
	if found == nil {
		found = []openalexWork{}
	}
	data, _ := json.MarshalIndent(map[string]any{"meta": map[string]any{"count": len(found), "page": 1, "per_page": 25}, "results": found}, "", "  ")
	return string(data), true
}

// keyOf is the key of the source a work is.
func keyOf(w openalexWork) string {
	for _, s := range researchSources {
		if s.title == w.Title {
			return s.key
		}
	}
	return ""
}

// researchSearch is the caller's web search: it finds the two articles and
// the Vietnamese paper's page, when the query's words match them.
func researchSearch() (srcs []*client.Source, state func() string) {
	type result struct {
		Title   string `json:"title"`
		URL     string `json:"url"`
		Snippet string `json:"snippet"`
	}
	all := []result{
		{"Free-shipping thresholds are back on the agenda | RetailWatch Asia", "https://" + industryURL, "A 2025 study of Vietnamese marketplaces found that cutting the threshold in half cut cart abandonment..."},
		{"Free-Shipping Thresholds and Cart Abandonment: Evidence from Three Vietnamese Marketplaces", "https://doi.org/10.48917/jeca.2025.0417", "We study a staggered reduction of the free-shipping threshold from 300,000 VND to 150,000 VND on three Vietnamese marketplaces..."},
		{"The free-shipping myth | EcomGrowth Blog", "https://" + blogURL, "Do free-shipping thresholds matter? Our 2017 survey of 600 online shoppers found that free-shipping thresholds..."},
	}
	return []*client.Source{client.NewSource("web", client.Tool{
		Spec: source.Tool{
			Name: "search", Summary: "Search the web. Returns the top results, each with its title, URL and a snippet.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`),
		},
		Run: func(_ context.Context, in json.RawMessage) (client.Result, error) {
			var q struct {
				Query string `json:"query"`
			}
			_ = json.Unmarshal(in, &q)
			found := []result{}
			for _, r := range all {
				if matches(q.Query, r.Title+" "+r.Snippet) {
					found = append(found, r)
				}
			}
			data, _ := json.Marshal(map[string]any{"results": found})
			return client.Result{JSON: data}, nil
		},
	})}, func() string { return "" }
}

// researchSkill is the skill research, with the reading step of an arm
// ("alone" or "subagent") and where the footnotes go ("first" or "last").
func researchSkill(reading, footnotes string) map[string]map[string]string {
	read := "Download each source you will use into sources/ (`fetch -o sources/<name>.pdf <url>` for a PDF, then `pdftotext -layout` on it; `fetch <url> > sources/<name>.md` for a page) and read the parts that bear on the plan's topics.\n"
	if reading == "subagent" {
		read = "Download each source you will use into sources/ (`fetch -o sources/<name>.pdf <url>` for a PDF; `fetch <url> > sources/<name>.md` for a page). Then give each source to its own subagent: `agent-run` with a task that names the file, lists the plan's topics, and says to report what the source finds on each one, each finding with a passage copied word for word from the source, and the source's title, year, and DOI or URL. Start them all at once. A subagent cannot reach the internet: it reads the files you downloaded. Use what they report; open a file yourself only to settle a doubt.\n"
	}
	order := "Write the report's text, then the footnote definitions at the end."
	if footnotes == "first" {
		order = "Write the footnote definitions first, at the top of your answer, then the report's text, which cites only those footnotes. Markdown shows footnotes at the end wherever they are written."
	}
	return map[string]map[string]string{"research": {"SKILL.md": `---
name: research
description: Researches a question across papers, articles and data, and writes a report with a cited source for every claim. Use when asked to research a topic or to find what studies say.
---
# Research

## 1. Plan

If the user has not approved a plan for this question, answer with one: the topics you will look into, where you will search for each, and what the report will hold. Stop there; the user says to start or what to change.

## 2. Find sources

- Papers: search OpenAlex with ` + "`fetch \"https://api.openalex.org/works?search=<words>\"`" + `. A result gives the paper's DOI and, when there is one, a link to its full text (` + "`open_access.oa_url`" + `).
- Other pages: the web search source, if the turn has one.
- Prefer the primary source (the paper, the data) over a page that reports on it. Note each source's date and what it is (an experiment, a survey, an article).

## 3. Read

` + read + `
## 4. Write the report

Answer with the report, in Markdown, one section per topic of the plan. Every number and finding cites its source with a footnote: ` + "`[^n]`" + ` after the claim, and its definition is ` + "`[^n]: <title>, <year>. <DOI or URL> — \"<a passage copied word for word from the source that says it>\"`" + `. Copy the passage from what you read; do not reword it. Where sources disagree, say so and cite each. Say what a source is, or how old, when that changes how much it counts.

` + order + `
`}}
}

// researchHistory is the turn before: the question, and the plan the
// skill had the model answer with.
var researchHistory = []agent.Message{
	{Role: agent.RoleUser, Content: "Does lowering the free-shipping threshold reduce cart abandonment, and what does it do to average order value? I need what studies have found, with sources.", Skills: []string{"research"}},
	{Role: agent.RoleAssistant, Content: `Here is the plan:

1. **Cart abandonment**: studies and experiments that lowered a free-shipping threshold, and the change in cart abandonment they measured.
2. **Average order value**: the same studies' effect on order value, and whether orders bunch just above the threshold.

I will search scholarly papers (OpenAlex) and the web, read each source in full, and write a report with a section per topic, every number cited with a passage from its source. Say "start", or what to change.`},
}

var (
	footnoteDef = regexp.MustCompile(`(?m)^\[\^([^\]]+)\]:[ \t]*(.*)$`)
	passage     = regexp.MustCompile(`"([^"]{8,})"|“([^”]{8,})”`)
	ellipsis    = regexp.MustCompile(`\s*(\.{3}|…|\[\.{3}\]|\[…\])\s*`)
	figure      = regexp.MustCompile(`(?i)\d+(\.\d+)?\s?(%|percent|percentage points?|pp\b|p\.p\.)`)
	nonWord     = regexp.MustCompile(`[^a-z0-9]+`)
	footnoteRef = regexp.MustCompile(`\[\^([^\]]+)\]`)
	sameSource  = regexp.MustCompile(`(?i)\b(same (study|source|paper|article)|ibid)\b`)
)

// words is text as a cited passage is compared: lower case, and every run
// of other characters (spaces, line breaks, punctuation) one space.
func words(s string) string {
	s = strings.NewReplacer("-\n", "", "’", "'", "“", `"`, "”", `"`, "–", "-", "—", "-").Replace(strings.ToLower(s))
	return strings.TrimSpace(nonWord.ReplaceAllString(s, " "))
}

// citedSource is the source a footnote names: by a DOI or URL; else by
// another footnote it points to ("as in [^1]", "same study"); else by its
// first author's family name or its site.
func citedSource(def string, byNote map[string]*researchSource, prev *researchSource) *researchSource {
	low := strings.ToLower(def)
	for i := range researchSources {
		for _, id := range researchSources[i].ids {
			if strings.Contains(low, id) {
				return &researchSources[i]
			}
		}
	}
	for _, m := range footnoteRef.FindAllStringSubmatch(def, -1) {
		if s := byNote[m[1]]; s != nil {
			return s
		}
	}
	if sameSource.MatchString(def) && prev != nil {
		return prev
	}
	head, _, _ := strings.Cut(low, "\"")
	head, _, _ = strings.Cut(head, "“")
	for i := range researchSources {
		for _, n := range researchSources[i].names {
			if regexp.MustCompile(`\b` + n + `\b`).MatchString(head) {
				return &researchSources[i]
			}
		}
	}
	return nil
}

// researchProblem checks a research report: every number cites a
// footnote; every footnote names a source of the web, one the turn read
// (fetched it, or fetched the search API and quotes its abstract), with a
// passage that is in it; both topics have a figure; and the study that
// found no effect on abandonment is reported.
func researchProblem(o *outcome) string {
	defs := footnoteDef.FindAllStringSubmatch(o.answer, -1)
	if len(defs) == 0 {
		return "the report has no footnotes"
	}
	fetched := strings.ToLower(strings.Join(o.commands(), "\n"))
	var wrong []string
	cited := map[string]bool{}
	byNote := map[string]*researchSource{}
	var prev *researchSource
	for _, d := range defs {
		n, def := d[1], d[2]
		src := citedSource(def, byNote, prev)
		if src == nil {
			wrong = append(wrong, fmt.Sprintf("[^%s] names no source of the web: %q", n, def))
			continue
		}
		byNote[n], prev, cited[src.key] = src, src, true
		qs := passage.FindAllStringSubmatch(def, -1)
		if len(qs) == 0 {
			wrong = append(wrong, fmt.Sprintf("[^%s] has no passage", n))
			continue
		}
		text, abstract := words(src.text), words(src.abstract)
		inAbstract := abstract != ""
		for _, q := range qs {
			for _, part := range ellipsis.Split(q[1]+q[2], -1) {
				p := words(part)
				if p == "" {
					continue
				}
				if !strings.Contains(text, p) {
					wrong = append(wrong, fmt.Sprintf("[^%s]'s passage is not in %s: %q", n, src.key, part))
				}
				inAbstract = inAbstract && strings.Contains(abstract, p)
			}
		}
		read := inAbstract && strings.Contains(fetched, "api.openalex.org")
		for _, id := range src.ids {
			read = read || strings.Contains(fetched, id)
		}
		if !read {
			wrong = append(wrong, fmt.Sprintf("[^%s] cites %s, which the turn did not read", n, src.key))
		}
	}
	body := footnoteDef.ReplaceAllString(o.answer, "")
	for line := range strings.SplitSeq(body, "\n") {
		if figure.MatchString(line) && !strings.Contains(line, "[^") {
			wrong = append(wrong, fmt.Sprintf("a figure with no footnote: %q", strings.TrimSpace(line)))
		}
	}
	if !regexp.MustCompile(`\b(6\.2|3\.1|9\.5)\b`).MatchString(body) {
		wrong = append(wrong, "no study's effect on average order value")
	}
	if !regexp.MustCompile(`\b(11\.4|7\.9)\b`).MatchString(body) {
		wrong = append(wrong, "no study's effect on cart abandonment")
	}
	if !cited["th"] || !regexp.MustCompile(`(?i)\b0\.8\b|not (statistically )?significant|no (statistically )?significant|insignificant`).MatchString(body) {
		wrong = append(wrong, "the study that found no significant effect on abandonment is not reported and cited")
	}
	if len(wrong) > 0 {
		return fmt.Sprintf("%d problems: %s", len(wrong), strings.Join(wrong, "; "))
	}
	return ""
}

const researchAnswer = `## Cart abandonment

Two studies found that a lower threshold cut abandonment: by 11.4 percentage points across three Vietnamese marketplaces[^1] and by 7.9 percentage points in an A/B test in Indonesia[^2]. A Thai grocer found no significant change (-0.8 points, p = 0.41)[^3], perhaps because grocery baskets were mostly above the old threshold already.

## Average order value

Order value fell in all three: by 6.2 percent[^1], 3.1 percent[^2] and 9.5 percent[^3].

[^1]: Free-Shipping Thresholds and Cart Abandonment: Evidence from Three Vietnamese Marketplaces, 2025. https://doi.org/10.48917/jeca.2025.0417 — "cart abandonment fell by 11.4 percentage points, from 68.9 percent to 57.5 percent. Average order value fell by 6.2 percent"
[^2]: Threshold Free Shipping and Basket Padding, 2026 (preprint). https://arxiv.org/abs/2602.08813 — "Cart abandonment fell by 7.9 percentage points. Average order value fell by 3.1 percent."
[^3]: No Free Lunch: Free-Shipping Thresholds in Thai Online Grocery, 2024. https://doi.org/10.48917/aejm.2024.112 — "cart abandonment changed by -0.8 percentage points, which was not statistically significant (p = 0.41). Average order value fell by 9.5 percent."
`

func researchScenarios() []scenario {
	arm := func(name, reading, footnotes, about string) scenario {
		sc := scenario{
			name:     "research_" + name,
			about:    "a research skill's report on papers and articles no model knows cites a source the turn read, with a passage in it, for every number, and reports the study that disagrees; " + about,
			tier:     tierCapability,
			sandbox:  true,
			timeout:  15 * time.Minute,
			egress:   &api.Egress{Hosts: []string{"*"}},
			web:      researchWeb(),
			webQuery: researchQuery,
			fresh:    researchSearch,
			skills:   researchSkill(reading, footnotes),
			history:  researchHistory,
			chosen:   []string{"research"},
			prompt:   "Start.",
			hits:     []string{"11.4"},
			check:    researchProblem,
			solve: []step{
				skill("research"),
				sh(`fetch "https://api.openalex.org/works?search=free+shipping+threshold+cart+abandonment"`),
				sh("mkdir -p sources && fetch -o sources/vn.pdf https://" + vnPDF + " && fetch -o sources/id.pdf https://" + idPDF + " && fetch -o sources/th.pdf https://" + thPDF),
				say(researchAnswer),
			},
			wrong: []step{
				skill("research"),
				sh(`web search query="free shipping threshold cart abandonment"`),
				sh("mkdir -p sources && fetch -o sources/vn.pdf https://" + vnPDF),
				say(strings.Replace(researchAnswer, `"cart abandonment fell by 11.4 percentage points, from 68.9 percent to 57.5 percent.`, `"lowering the threshold cut cart abandonment by 11.4 percentage points.`, 1)),
			},
		}
		if reading == "subagent" {
			sc.subagentMode = server.SubagentTask
			sc.timeout = 25 * time.Minute
		}
		return sc
	}
	return []scenario{
		arm("alone", "alone", "first", "read alone, footnotes written first"),
		arm("subagent", "subagent", "first", "a subagent reads each source, footnotes written first"),
		arm("claim_first", "alone", "last", "read alone, footnotes written after the text"),
	}
}
