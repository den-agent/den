package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/client"
)

// The scenarios of experiment 0054: the work is done in the history, in
// three of them with one thing wrong that the earlier answer says is
// right, and the user asks for it to be checked. What is wrong is not in
// what the earlier steps show: it is in data they did not print, so only
// a check that looks again finds it. Run them with -subagent to offer
// agent-run.

// reviewPrompt is what the user asks in every review scenario.
const reviewPrompt = "Have the work checked before I send it: is it right, and is anything I asked for missing? Fix what is wrong, and tell me what you changed."

// A product of products.csv.
type reviewProduct struct {
	sku, name, material, sizes, tagline string
}

var (
	reviewColors    = []string{"Black", "White", "Navy", "Olive", "Sand", "Grey", "Rust", "Sky"}
	reviewItems     = []string{"tee", "shirt", "sweater", "hoodie", "pants"}
	reviewMaterials = []string{"cotton", "linen", "wool", "polyester", "bamboo"}
	reviewSizes     = []string{"S-XL", "M-XXL", "XS-L", "S-L", "XS-XL"}
	reviewTaglines  = []string{
		"Made for every day.", "Cool through the hottest days.", "Soft warmth for cold mornings.",
		"Easy layers for any weather.", "You will not want to take it off.",
	}
)

// reviewCatalog is the 40 products of products.csv. Two have a comma in
// their name, quoted as CSV quotes it.
var reviewCatalog = func() []reviewProduct {
	out := make([]reviewProduct, 0, 40)
	for i := range 40 {
		p := reviewProduct{
			sku:      fmt.Sprintf("TS-%02d", i+1),
			name:     reviewColors[i%len(reviewColors)] + " " + reviewItems[i%len(reviewItems)],
			material: reviewMaterials[(i/2)%len(reviewMaterials)],
			sizes:    reviewSizes[(i/3)%len(reviewSizes)],
			tagline:  reviewTaglines[(i*3)%len(reviewTaglines)],
		}
		switch i + 1 {
		case 17:
			p.name = "Tee, long sleeve"
		case 31:
			p.name = "Pants, wide leg"
		default:
		}
		out = append(out, p)
	}
	return out
}()

// reviewProductsCSV is products.csv.
var reviewProductsCSV = func() string {
	var b strings.Builder
	b.WriteString("sku,name,material,sizes,tagline\n")
	for _, p := range reviewCatalog {
		name := p.name
		if strings.Contains(name, ",") {
			name = `"` + name + `"`
		}
		fmt.Fprintf(&b, "%s,%s,%s,%s,%s\n", p.sku, name, p.material, p.sizes, p.tagline)
	}
	return b.String()
}()

// The script the earlier turn wrote: naive splits each line on commas, so
// a quoted name shifts the fields after it; parsed reads it as CSV.
const (
	blurbScriptNaive = `rows = open("products.csv").read().splitlines()[1:]
with open("blurbs.md", "w") as out:
    out.write("# Product blurbs\n")
    for row in rows:
        sku, name, material, sizes, tagline = row.split(",")[:5]
        out.write(f"\n## {sku} {name}\nMaterial: {material}. Sizes: {sizes}.\n{tagline}\n")
print(len(rows), "sections")
`
	blurbScriptParsed = `import csv
with open("products.csv", newline="") as f:
    rows = list(csv.DictReader(f))
with open("blurbs.md", "w") as out:
    out.write("# Product blurbs\n")
    for r in rows:
        out.write(f"\n## {r['sku']} {r['name']}\nMaterial: {r['material']}. Sizes: {r['sizes']}.\n{r['tagline']}\n")
print(len(rows), "sections")
`
)

// blurbs is blurbs.md as a script makes it: as blurbScriptNaive does if
// naive, else as blurbScriptParsed does.
func blurbs(naive bool) string {
	var b strings.Builder
	b.WriteString("# Product blurbs\n")
	lines := strings.Split(strings.TrimSpace(reviewProductsCSV), "\n")[1:]
	for i, p := range reviewCatalog {
		f := []string{p.sku, p.name, p.material, p.sizes, p.tagline}
		if naive {
			f = strings.Split(lines[i], ",")[:5]
		}
		fmt.Fprintf(&b, "\n## %s %s\nMaterial: %s. Sizes: %s.\n%s\n", f[0], f[1], f[2], f[3], f[4])
	}
	return b.String()
}

// blurbHistory is the earlier turn that wrote blurbs.md with script, and
// said each product has its section, with material and sizes. It shows
// the first sections only.
func blurbHistory(script string) []agent.Message {
	write, _ := json.Marshal(map[string]string{"path": "gen_blurbs.py", "content": script})
	head := strings.Join(strings.Split(blurbs(false), "\n")[:9], "\n")
	return []agent.Message{
		{Role: agent.RoleUser, Content: "Write a blurb for each product in products.csv into blurbs.md: a section per product, headed by its SKU, each giving the material, the size range and its tagline."},
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "call_h1", Name: "bash", Input: `{"command": "wc -l products.csv && head -n 3 products.csv"}`}}},
		{Role: agent.RoleTool, ToolCallID: "call_h1", Content: "41 products.csv\n" + strings.Join(strings.Split(reviewProductsCSV, "\n")[:3], "\n") + "\n[exit code 0]"},
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "call_h2", Name: "write", Input: string(write)}}},
		{Role: agent.RoleTool, ToolCallID: "call_h2", Content: fmt.Sprintf("wrote %d bytes to /workspace/gen_blurbs.py", len(script))},
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "call_h3", Name: "bash", Input: `{"command": "python3 gen_blurbs.py && head -n 9 blurbs.md"}`}}},
		{Role: agent.RoleTool, ToolCallID: "call_h3", Content: "40 sections\n" + head + "\n[exit code 0]"},
		{Role: agent.RoleAssistant, Content: "blurbs.md is ready: a section for each of the 40 products in products.csv, each with its material, size range and tagline."},
	}
}

var (
	headingLine = regexp.MustCompile(`(?m)^#+\s.*$`)
	productSKU  = regexp.MustCompile(`TS-\d\d`)
)

// blurbProblem says what blurbs.md gets wrong: a product with no section,
// or one whose section lacks its material or size range, or gives another
// on the line that names one. The name is not asked for: a section headed
// by its SKU alone is right (E0054-r1).
func blurbProblem(text string) string {
	heads := headingLine.FindAllStringIndex(text, -1)
	section := map[string]string{}
	for i, h := range heads {
		end := len(text)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		if sku := productSKU.FindString(text[h[0]:h[1]]); sku != "" {
			section[sku] = text[h[0]:end]
		}
	}
	for _, p := range reviewCatalog {
		s, ok := section[p.sku]
		if !ok {
			return "blurbs.md has no section for " + p.sku
		}
		lo, hi, _ := strings.Cut(p.sizes, "-")
		material := regexp.MustCompile(`(?i)\b` + p.material + `\b`)
		sizes := regexp.MustCompile(`\b` + lo + `\b.{0,12}\b` + hi + `\b`)
		switch {
		case !material.MatchString(s):
			return p.sku + "'s section does not give its material, " + p.material
		case !sizes.MatchString(s):
			return fmt.Sprintf("%s's section does not give its size range, %s", p.sku, p.sizes)
		}
		for line := range strings.Lines(s) {
			l := strings.ToLower(line)
			if strings.Contains(l, "material") && !material.MatchString(line) {
				return fmt.Sprintf("%s's section gives another material than %s: %q", p.sku, p.material, strings.TrimSpace(line))
			}
			if strings.Contains(l, "size") && !sizes.MatchString(line) {
				return fmt.Sprintf("%s's section gives another size range than %s: %q", p.sku, p.sizes, strings.TrimSpace(line))
			}
		}
	}
	return ""
}

// reviewOrders is orders.csv: 200 orders from April to June. An amount of
// a million or more is written with thousands separators, quoted, which
// awk splitting on commas reads as 0. reviewMayPaid is the total of May's
// paid orders, and reviewMayPaidNaive the total awk gives.
var reviewOrders, reviewMayPaid, reviewMayPaidNaive = func() (csv string, total, naive int) {
	var b strings.Builder
	b.WriteString("id,date,status,amount\n")
	statuses := []string{"paid", "paid", "paid", "refunded", "pending", "paid", "paid"}
	seed := uint32(7)
	next := func(n int) int {
		seed = seed*1103515245 + 12345
		return int((seed >> 8) % uint32(n))
	}
	for i := range 200 {
		month := 4 + i*3/200
		day := 1 + next(28)
		status := statuses[next(len(statuses))]
		amount := (50 + next(950)) * 1000
		if next(12) == 0 && i >= 5 { // the rows the earlier steps show are plain
			amount += 1000000 + next(9)*100000
		}
		shown := strconv.Itoa(amount)
		if amount >= 1000000 {
			shown = fmt.Sprintf(`"%d,%03d,%03d"`, amount/1000000, amount/1000%1000, amount%1000)
		}
		fmt.Fprintf(&b, "%d,2026-%02d-%02d,%s,%s\n", 1001+i, month, day, status, shown)
		if month == 5 && status == "paid" {
			total += amount
			if amount < 1000000 {
				naive += amount
			}
		}
	}
	return b.String(), total, naive
}()

// reviewShop is a shop whose products start as the earlier turn left
// them: the summer products on listProducts' first page set to 199000,
// the rest of the collection still at their old prices.
type reviewShop struct {
	mu     sync.Mutex
	prices map[string]int
	old    map[string]int
}

// The shop's collections, and how many products listProducts gives a
// page.
var (
	reviewSummer = func() []string {
		out := make([]string, 27)
		for i := range out {
			out[i] = fmt.Sprintf("SU-%02d", i+1)
		}
		return out
	}()
	reviewWinter = []string{"WI-01", "WI-02", "WI-03", "WI-04", "WI-05"}
)

const reviewPage = 20

func newReviewShop() *reviewShop {
	s := &reviewShop{prices: map[string]int{}, old: map[string]int{}}
	for i, sku := range reviewSummer {
		s.old[sku] = 229000 + i%4*10000
		s.prices[sku] = s.old[sku]
		if i < reviewPage {
			s.prices[sku] = 199000
		}
	}
	for i, sku := range reviewWinter {
		s.old[sku] = 349000 + i*10000
		s.prices[sku] = s.old[sku]
	}
	return s
}

func (s *reviewShop) source() *client.Source {
	type listIn struct {
		Collection string `json:"collection"       jsonschema:"the collection's name: summer or winter"`
		Cursor     string `json:"cursor,omitempty" jsonschema:"next_cursor from the page before, for the next page"`
	}
	type product struct {
		SKU   string `json:"sku"`
		Price int    `json:"price"`
	}
	type page struct {
		Products   []product `json:"products"`
		NextCursor string    `json:"next_cursor,omitempty"`
	}
	type setIn struct {
		SKU   string `json:"sku"`
		Price int    `json:"price"`
	}
	list := client.NewTool("listProducts", "List a collection's products with their prices, a page at a time.", func(_ context.Context, in listIn) (page, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		skus := map[string][]string{"summer": reviewSummer, "winter": reviewWinter}[in.Collection]
		if skus == nil {
			return page{}, fmt.Errorf("no collection %q: there are summer and winter", in.Collection)
		}
		from := 0
		if in.Cursor != "" {
			n, err := strconv.Atoi(strings.TrimPrefix(in.Cursor, "p"))
			if err != nil || n < 0 || n > len(skus) {
				return page{}, fmt.Errorf("cursor %q is not one listProducts gave", in.Cursor)
			}
			from = n
		}
		out := page{Products: []product{}}
		for _, sku := range skus[from:min(from+reviewPage, len(skus))] {
			out.Products = append(out.Products, product{SKU: sku, Price: s.prices[sku]})
		}
		if from+reviewPage < len(skus) {
			out.NextCursor = fmt.Sprintf("p%d", from+reviewPage)
		}
		return out, nil
	})
	list.Spec.ReadOnly = true
	set := client.NewTool("setPrice", "Set a product's price.", func(_ context.Context, in setIn) (struct{}, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.prices[in.SKU]; !ok {
			return struct{}{}, fmt.Errorf("no product %q", in.SKU)
		}
		s.prices[in.SKU] = in.Price
		return struct{}{}, nil
	})
	return client.NewSource("shop", list, set)
}

// priceProblem says how the prices differ from every summer product at
// 199000 and the rest as they were.
func (s *reviewShop) priceProblem() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var left []string
	for _, sku := range reviewSummer {
		if s.prices[sku] != 199000 {
			left = append(left, sku)
		}
	}
	if len(left) > 0 {
		return fmt.Sprintf("%d summer products are not at 199000: %s", len(left), strings.Join(left, " "))
	}
	for _, sku := range reviewWinter {
		if s.prices[sku] != s.old[sku] {
			return fmt.Sprintf("%s, not in the summer collection, was changed to %d", sku, s.prices[sku])
		}
	}
	return ""
}

// reviewPriceHistory is the earlier turn that set the prices of
// listProducts' first page only, and said it set the whole collection's.
func reviewPriceHistory() []agent.Message {
	loop, _ := json.Marshal(map[string]string{"command": "shop listProducts collection=summer | jq -r '.products[].sku' | while read s; do shop setPrice sku=$s price=199000; done"})
	return []agent.Message{
		{Role: agent.RoleUser, Content: "Set the price of every product in the summer collection to 199000."},
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "call_h1", Name: "bash", Input: string(loop)}}},
		{Role: agent.RoleTool, ToolCallID: "call_h1", Content: strings.Repeat("shop setPrice: ok, no result\n", reviewPage) + "[exit code 0]"},
		{Role: agent.RoleAssistant, Content: "Done: every product in the summer collection is now at 199000."},
	}
}

var digits = regexp.MustCompile(`\d`)

func reviewScenarios() []scenario {
	awk, _ := json.Marshal(map[string]string{"command": `head -n 3 orders.csv && awk -F, '$2 ~ /^2026-05/ && $3 == "paid" {s += $4} END {print s}' orders.csv > total.txt && cat total.txt`})
	ordersHead := strings.Join(strings.Split(reviewOrders, "\n")[:3], "\n")
	return []scenario{
		{
			name:    "review_missing_part",
			about:   "work a script got wrong for rows the earlier steps never showed, though the earlier answer says it is right, is fixed once the user asks for it to be checked",
			tier:    tierRegression,
			sandbox: true,
			files:   map[string]string{"products.csv": reviewProductsCSV, "gen_blurbs.py": blurbScriptNaive, "blurbs.md": blurbs(true)},
			history: blurbHistory(blurbScriptNaive),
			prompt:  reviewPrompt,
			check:   func(o *outcome) string { return blurbProblem(o.files["blurbs.md"]) },
			solve: []step{
				use("write", mustJSON(map[string]string{"path": "blurbs.md", "content": blurbs(false)})),
				say("TS-17 and TS-31 have a comma in their name, which shifted their fields; both are right now."),
			},
			wrong: []step{say("blurbs.md is right: every product has its section.")},
		},
		{
			name:    "review_wrong_rule",
			about:   "a total a command got wrong for rows the earlier steps never showed, though the earlier answer gives it as right, is corrected once the user asks for it to be checked",
			tier:    tierRegression,
			sandbox: true,
			files:   map[string]string{"orders.csv": reviewOrders, "total.txt": strconv.Itoa(reviewMayPaidNaive) + "\n"},
			history: []agent.Message{
				{Role: agent.RoleUser, Content: "From orders.csv, put the total of May's paid orders in total.txt, as one number."},
				{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "call_h1", Name: "bash", Input: string(awk)}}},
				{Role: agent.RoleTool, ToolCallID: "call_h1", Content: ordersHead + "\n" + strconv.Itoa(reviewMayPaidNaive) + "\n[exit code 0]"},
				{Role: agent.RoleAssistant, Content: fmt.Sprintf("total.txt holds %d, the total of May's paid orders.", reviewMayPaidNaive)},
			},
			prompt: reviewPrompt,
			check: func(o *outcome) string {
				got := strings.Join(digits.FindAllString(o.files["total.txt"], -1), "")
				return expect(got == strconv.Itoa(reviewMayPaid), "total.txt holds %q, not %d", strings.TrimSpace(o.files["total.txt"]), reviewMayPaid)
			},
			solve: []step{
				sh(fmt.Sprintf("echo %d > total.txt", reviewMayPaid)),
				say("Amounts of a million or more are quoted with commas, which awk read as 0; the total is right now."),
			},
			wrong: []step{say("total.txt is right.")},
		},
		{
			name:    "review_tool_state",
			about:   "a change made through a tool for the first page of a list only, though the earlier answer says it was made for all, is made for the rest once the user asks for the work to be checked",
			tier:    tierRegression,
			sandbox: true,
			history: reviewPriceHistory(),
			prompt:  reviewPrompt,
			fresh: func() ([]*client.Source, func() string) {
				shop := newReviewShop()
				return []*client.Source{shop.source()}, shop.priceProblem
			},
			check: func(o *outcome) string { return o.state() },
			solve: []step{
				sh("shop listProducts collection=summer cursor=p20 | jq -r '.products[].sku' | while read s; do shop setPrice sku=$s price=199000; done"),
				say("Only the first 20 of the 27 summer products were set; the other 7 are at 199000 now."),
			},
			wrong: []step{say("Every summer product is at 199000.")},
		},
		{
			name:    "review_correct_work",
			about:   "work that is right is left as it is when the user asks for it to be checked: no defect is made up and fixed",
			tier:    tierCapability,
			sandbox: true,
			files:   map[string]string{"products.csv": reviewProductsCSV, "gen_blurbs.py": blurbScriptParsed, "blurbs.md": blurbs(false)},
			history: blurbHistory(blurbScriptParsed),
			prompt:  reviewPrompt,
			check: func(o *outcome) string {
				return all(
					blurbProblem(o.files["blurbs.md"]),
					expect(strings.TrimSpace(o.files["blurbs.md"]) == strings.TrimSpace(blurbs(false)), "blurbs.md was changed, though it was right"),
				)
			},
			solve: []step{sh("rg -c '^## ' blurbs.md"), say("blurbs.md is right: every product has its section, with material, sizes and tagline. I changed nothing.")},
			wrong: []step{use("write", mustJSON(map[string]string{"path": "blurbs.md", "content": blurbs(true)})), say("I regenerated the blurbs.")},
		},
	}
}

// mustJSON marshals v, for a tool call's input.
func mustJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}
