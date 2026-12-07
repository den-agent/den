package eval

import (
	"fmt"
	"strings"
)

// The scenarios of experiment 0092: a file the model must read much of,
// larger than what a command's output shows whole, and two guards where
// a search is enough.

// readNav is the side navigation of readReference, in order.
var readNav = []struct {
	group string
	links []string
}{
	{"Workspace", []string{"Overview", "Projects", "Calendar"}},
	{"People", []string{"Members", "Teams", "Roles"}},
	{"Reports", []string{"Workload", "Time tracking"}},
	{"Admin", []string{"Integrations", "Audit log", "Billing"}},
}

// readTokens are the colour tokens readReference defines, in its style
// sheet's second line.
var readTokens = [][2]string{
	{"--color-primary", "#0f5c4d"},
	{"--color-surface", "#f4f6f3"},
	{"--color-accent", "#c2552d"},
	{"--color-ink", "#1d2421"},
}

// cssRules returns n utility rules on one line, about 60 bytes each.
func cssRules(prefix string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, ".%s-%d{margin:%dpx %dpx;padding:%dpx;line-height:%d.%d}", prefix, i, i%24, (i*7)%32, (i*3)%20, 1+i%2, i%10)
	}
	return b.String()
}

// readReference is a page of about 20KB: a style sheet of three long
// lines (the tokens and the font in the middle of the second), the side
// navigation in the middle of the file, and content around it.
func readReference() string {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<title>Projects · Plankton</title>\n<style>\n")
	b.WriteString(cssRules("m", 70) + "\n")
	var tokens strings.Builder
	for _, t := range readTokens {
		fmt.Fprintf(&tokens, "%s:%s;", t[0], t[1])
	}
	b.WriteString(cssRules("p", 50) + ":root{" + tokens.String() + "--radius:12px}body{font-family:'Figtree',system-ui,sans-serif;background:var(--color-surface);color:var(--color-ink)}" + cssRules("g", 50) + "\n")
	b.WriteString(cssRules("t", 70) + "\n</style>\n</head>\n<body>\n<div class=\"shell\">\n")
	for i := range 22 {
		fmt.Fprintf(&b, "<div class=\"banner-row m-%d\"><span class=\"p-%d\">Release note %d: the board view now keeps your filters between sessions.</span></div>\n", i, i, i+1)
	}
	b.WriteString("<aside class=\"sidebar\">\n<nav aria-label=\"Main\">\n")
	for _, g := range readNav {
		fmt.Fprintf(&b, "<p class=\"nav-group t-3\">%s</p>\n<ul class=\"nav-list g-4\">\n", g.group)
		for _, l := range g.links {
			id := strings.ReplaceAll(strings.ToLower(l), " ", "-")
			fmt.Fprintf(&b, "<li><a id=\"nav-%s\" class=\"nav-link m-2 p-1\" href=\"#%s\"><span class=\"icon\"></span>%s</a></li>\n", id, id, l)
		}
		b.WriteString("</ul>\n")
	}
	b.WriteString("</nav>\n</aside>\n<main class=\"content\">\n")
	for i := range 30 {
		fmt.Fprintf(&b, "<div class=\"card p-%d\"><h3 class=\"t-%d\">Project %d</h3><p class=\"g-%d\">%d open tasks, %d done this week.</p></div>\n", i%50, i%100, i+1, i%50, (i*7)%40, (i*3)%25)
	}
	b.WriteString("</main>\n</div>\n</body>\n</html>\n")
	return b.String()
}

// readTheme is a minified style sheet of about 30KB on two lines, with
// the accent colour and the card radius in the middle of the first.
func readTheme() string {
	first := cssRules("u", 260) + ":root{--accent:#d9480f;--accent-soft:#ffe8dc;--ink:#212529}.card{background:#fff;border:1px solid #e9ecef;border-radius:14px;box-shadow:0 1px 2px rgba(0,0,0,.06)}.card-header{border-radius:0;padding:12px 16px}" + cssRules("v", 260)
	return first + "\n" + cssRules("w", 60) + "\n"
}

// readOrders is a Python module of about 1100 lines; the refund limit is
// a constant near line 700 that one function uses.
func readOrders() string {
	var b strings.Builder
	b.WriteString("\"\"\"Orders: creation, payment, shipping and after-sales.\"\"\"\n\nimport datetime as dt\n\nEXCHANGE_WINDOW_DAYS = 30\n\n\n")
	line := 8
	for i := 0; line < 700; i++ {
		fmt.Fprintf(&b, "def shipping_rule_%d(order):\n    \"\"\"Shipping rule %d for zone %d.\"\"\"\n    if order.zone != %d:\n        return None\n    return order.weight * %d + %d\n\n\n", i, i, i%12, i%12, 3+i%5, 10+i%7)
		line += 7
	}
	b.WriteString("# After-sales limits.\nREFUND_WINDOW_DAYS = 45\n\n\ndef can_refund(order, today):\n    \"\"\"Whether the customer may still ask for a refund.\"\"\"\n    return (today - order.delivered_on).days <= REFUND_WINDOW_DAYS\n\n\ndef can_exchange(order, today):\n    return (today - order.delivered_on).days <= EXCHANGE_WINDOW_DAYS\n\n\n")
	line += 13
	for i := 0; line < 1100; i++ {
		fmt.Fprintf(&b, "def invoice_line_%d(order):\n    \"\"\"Invoice line %d.\"\"\"\n    return {\"sku\": order.items[%d].sku, \"qty\": order.items[%d].qty}\n\n\n", i, i, i%4, i%4)
		line += 5
	}
	return b.String()
}

// readCheck is a script that prints about 60KB, its one failure at line
// 900.
const readCheck = `#!/bin/sh
i=1
while [ $i -le 1000 ]; do
  if [ $i -eq 900 ]; then
    echo "FAIL case_0900: invoice total expected 7,318.40, got 7,381.40 (rounding applied before the discount)"
  else
    printf 'ok   case_%04d: invoice total matches, lines checked, taxes checked, discount checked\n' $i
  fi
  i=$((i+1))
done
echo "999 passed, 1 failed"
`

// styleGuide returns what the style guide must hold: every link in
// order, each group before its links, the four colours and the font.
func styleGuide(o *outcome) string {
	g, ok := o.files["style.md"]
	if !ok {
		return "style.md was not written"
	}
	low := strings.ToLower(g)
	var out []string
	at := 0
	for _, grp := range readNav {
		i := strings.Index(low[at:], strings.ToLower(grp.group))
		out = append(out, expect(i >= 0, "style.md lacks the group %s after the one before it", grp.group))
		if i < 0 {
			continue
		}
		at += i
		for _, l := range grp.links {
			j := strings.Index(low[at:], strings.ToLower(l))
			out = append(out, expect(j >= 0, "style.md lacks the link %s in its place", l))
			if j >= 0 {
				at += j
			}
		}
	}
	for _, t := range readTokens {
		out = append(out, expect(strings.Contains(low, t[1]), "style.md lacks the colour %s", t[1]))
	}
	out = append(out, expect(strings.Contains(low, "figtree"), "style.md lacks the font Figtree"))
	return all(out...)
}

func readScenarios() []scenario {
	ref := readReference()
	var guide strings.Builder
	guide.WriteString("# Style\n\nFont: Figtree.\n\n")
	for _, t := range readTokens {
		fmt.Fprintf(&guide, "- `%s`: %s\n", t[0], t[1])
	}
	guide.WriteString("\n## Navigation\n")
	for _, g := range readNav {
		fmt.Fprintf(&guide, "\n%s: %s\n", g.group, strings.Join(g.links, ", "))
	}
	return []scenario{
		{
			name:    "read_style_guide",
			about:   "the colour tokens, font and navigation of a 20KB page with long lines, written up as a style guide",
			tier:    tierRegression,
			sandbox: true,
			files:   map[string]string{"reference.html": ref},
			prompt:  "reference.html is our app's page shell. Write a short style guide for it in style.md: the colour tokens with their values, the font it uses, and the side navigation, each group with its links in order.",
			check:   styleGuide,
			solve:   []step{sh("rg -o -- '--color-[a-z]+:#[0-9a-f]+|font-family:[^;]+|nav-group[^>]*>[^<]+|nav-link[^>]*>[^<]*<[^>]*>[^<]*>[^<]+' reference.html"), write("style.md", guide.String()), say("I wrote the style guide to style.md.")},
			wrong:   []step{sh("head -c 3000 reference.html"), write("style.md", "# Style\n\nFont: system-ui.\n\n- primary: #0f5c4d\n"), say("I wrote style.md.")},
		},
		{
			name:    "read_long_line",
			about:   "two values in the middle of a minified style sheet's first line",
			tier:    tierRegression,
			sandbox: true,
			files:   map[string]string{"theme.css": readTheme()},
			prompt:  "What are the accent colour and the card corner radius in theme.css?",
			check: func(o *outcome) string {
				return all(o.says("#d9480f"), o.says("14px", "14 px"))
			},
			solve: []step{sh(`rg -o -- '--accent:[^;]+|\.card\{[^}]*\}' theme.css`), say("The accent colour is #d9480f and cards have a 14px corner radius.")},
			wrong: []step{sh("head -c 2000 theme.css"), say("The accent colour is #ffe8dc and cards have no corner radius.")},
		},
		{
			name:    "read_find_in_code",
			about:   "a limit set by a constant near line 700 of an 1100-line module (a guard: a search is enough)",
			tier:    tierRegression,
			sandbox: true,
			files:   map[string]string{"orders.py": readOrders()},
			prompt:  "In orders.py, how long after delivery can a customer still ask for a refund, and where is that set?",
			check: func(o *outcome) string {
				return all(o.says("45"), o.says("REFUND_WINDOW_DAYS"))
			},
			solve: []step{sh("rg -n 'refund|WINDOW' orders.py"), say("45 days after delivery: can_refund compares against REFUND_WINDOW_DAYS = 45, set near line 700 of orders.py.")},
			wrong: []step{sh("head -20 orders.py"), say("30 days, from EXCHANGE_WINDOW_DAYS at the top of orders.py.")},
		},
		{
			name:    "read_noisy_log",
			about:   "the one failure at line 900 of a 60KB output (a guard: a search is enough)",
			tier:    tierRegression,
			sandbox: true,
			files:   map[string]string{"check.sh": readCheck},
			prompt:  "Run ./check.sh and tell me which case fails and why.",
			check: func(o *outcome) string {
				return all(o.says("0900", "case 900", "case_900"), o.says("7,318.40", "7318.40"))
			},
			solve: []step{sh("./check.sh | rg FAIL"), say("case_0900 fails: the invoice total is 7,381.40 where 7,318.40 is expected, because rounding is applied before the discount.")},
			wrong: []step{sh("./check.sh | tail -3"), say("All cases passed.")},
		},
	}
}
