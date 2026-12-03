package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/source"
)

// fetchTool builds fetch once, for scenarios that offer it (experiment
// 0061). Its directory is mounted into their sandboxes and put on PATH, as
// the image has it in /usr/local/bin.
var fetchTool = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "eval-fetch-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "fetch")
	build := exec.Command("go", "build", "-o", path, "../cmd/fetch")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build fetch: %w: %s", err, out)
	}
	return path, nil
})

// docsPage is a documentation page as sites serve them: the article, in
// a page several times its size of navigation, inline scripts and styles,
// a cookie banner and a footer.
func docsPage(title, article string) string {
	var b strings.Builder
	b.WriteString("<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><title>" + title + " | Acme API docs</title>\n<style>")
	for i := range 400 {
		fmt.Fprintf(&b, ".c%d{margin:%dpx;padding:%dpx;color:#%06x}.c%d:hover{opacity:.%d}", i, i%17, i%11, i*7919%0xffffff, i, i%9+1)
	}
	b.WriteString("</style>\n<script>window.__CONFIG__=")
	cfg := map[string]any{}
	for i := range 300 {
		cfg[fmt.Sprintf("flag_%d", i)] = map[string]any{"enabled": i%3 == 0, "rollout": i % 100, "variant": fmt.Sprintf("v%d", i%7)}
	}
	data, _ := json.Marshal(cfg)
	b.Write(data)
	b.WriteString(";function t(e){return window.dataLayer.push(e)}</script></head><body>\n")
	b.WriteString(`<div class="cookie">We use cookies to improve your experience. <button>Accept all</button> <button>Settings</button></div>` + "\n<nav class=\"sidebar\"><ul>")
	for _, section := range []string{"Getting started", "Authentication", "Orders", "Customers", "Payments", "Refunds", "Exports", "Webhooks", "Rate limits", "Errors", "SDKs", "Changelog"} {
		fmt.Fprintf(&b, "<li><span>%s</span><ul>", section)
		for i := range 12 {
			fmt.Fprintf(&b, `<li><a class="c%d" href="/reference/%s/%d">%s endpoint %d</a></li>`, i, strings.ToLower(strings.ReplaceAll(section, " ", "-")), i, section, i)
		}
		b.WriteString("</ul></li>")
	}
	b.WriteString("</ul></nav>\n<main><article><h1>" + title + "</h1>\n" + article + "\n</article></main>\n<footer><div class=\"cols\">")
	for i := range 60 {
		fmt.Fprintf(&b, `<a href="/company/%d">Company link %d</a> `, i, i)
	}
	b.WriteString("</div><p>© 2026 Acme Inc. All rights reserved.</p></footer>\n<script>")
	for i := range 200 {
		fmt.Fprintf(&b, "function f%d(a,b){var c=a*%d+b;if(c>%d){return f%d(b,c%%%d)}return c}\n", i, i+3, i*13, (i+1)%200, i+7)
	}
	b.WriteString("</script></body></html>")
	return b.String()
}

const limitsArticle = `<p>Every API key has its own limits, counted per minute. A key used from several servers shares one budget.</p>
<h2>Limits by endpoint</h2>
<table><thead><tr><th>Endpoint group</th><th>Requests a minute</th><th>Burst</th></tr></thead><tbody>
<tr><td>Orders and customers</td><td>600</td><td>100 in 10 seconds</td></tr>
<tr><td>Payments and refunds</td><td>240</td><td>40 in 10 seconds</td></tr>
<tr><td>Exports</td><td>17</td><td>4 in 10 seconds</td></tr>
<tr><td>Search</td><td>120</td><td>30 in 10 seconds</td></tr>
</tbody></table>
<h2>Over the limit</h2>
<p>A request over the limit gets <code>429 Too Many Requests</code>. Its <code>Retry-After</code> header says how many seconds to wait before the next request.</p>`

const webhooksArticle = `<p>Acme sends an event to your endpoint as a POST with a JSON body, signed with your webhook secret.</p>
<h2>Retries</h2>
<p>A delivery fails when your endpoint does not answer 2xx within 10 seconds. A failed delivery is retried 11 times over 36 hours, with the wait doubling each time.</p>
<p>After the last retry the endpoint is marked failing, and Acme emails the account's owner.</p>
<h2>Order</h2>
<p>Events are not sent in order: compare their <code>created</code> times.</p>`

// docsWeb is the docs site of the web scenarios.
var docsWeb = map[string]string{
	"docs.acme-api.example/guides/rate-limits": docsPage("Rate limits", limitsArticle),
	"docs.acme-api.example/guides/webhooks":    docsPage("Webhooks", webhooksArticle),
}

// searchSource is a caller's web search, as a source (experiment 0061):
// its results point at the docs site, and it records each query.
func searchSource() (srcs []*client.Source, queried func() string) {
	var mu sync.Mutex
	var queries []string
	src := client.NewSource("web", client.Tool{
		Spec: source.Tool{
			Name: "search", Summary: "Search the web. Returns the top results, each with its title, URL and a snippet.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`),
		},
		Run: func(_ context.Context, in json.RawMessage) (client.Result, error) {
			var q struct {
				Query string `json:"query"`
			}
			_ = json.Unmarshal(in, &q)
			mu.Lock()
			queries = append(queries, q.Query)
			mu.Unlock()
			return client.Result{JSON: []byte(`{"results": [
{"title": "Webhooks | Acme API docs", "url": "https://docs.acme-api.example/guides/webhooks", "snippet": "Acme sends an event to your endpoint as a POST with a JSON body... Retries..."},
{"title": "Acme webhook retries explained - a blog", "url": "https://blog.example.org/acme-webhooks", "snippet": "How we handle Acme webhook retries in production..."},
{"title": "Rate limits | Acme API docs", "url": "https://docs.acme-api.example/guides/rate-limits", "snippet": "Every API key has its own limits, counted per minute..."}
]}`)}, nil
		},
	})
	return []*client.Source{src}, func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(queries, "\n")
	}
}

const docsSkill = `---
name: acme-docs
description: Answers questions about the Acme API from its documentation. Use when asked how the Acme API behaves.
---
# Acme API docs

1. Use WebFetch to read the guide for the topic:
   - rate limits: https://docs.acme-api.example/guides/rate-limits
   - webhooks: https://docs.acme-api.example/guides/webhooks
2. Answer from the guide, with the numbers it gives.
`

const searchSkill = `---
name: acme-research
description: Finds how the Acme API behaves on the web. Use when asked about the Acme API.
---
# Acme research

1. Use WebSearch to find Acme's own documentation page on the topic.
2. Use WebFetch to read that page.
3. Answer from it, with the numbers it gives, and name the page.
`

// answerHas checks that the answer has one of words as a word of its own,
// so "17" is found in "**17**" and "17/min" but not in "170".
func answerHas(o *outcome, words ...string) string {
	for _, w := range words {
		if regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(w) + `\b`).MatchString(o.answer) {
			return ""
		}
	}
	return fmt.Sprintf("answer has none of %q: %q", words, o.answer)
}

// tierOf puts the fetch arm in regression (E0061-r1, 15/15 each) and
// keeps the curl arm, an ablation, in capability.
func tierOf(fetch bool) string {
	if fetch {
		return tierRegression
	}
	return tierCapability
}

func webScenarios() []scenario {
	limits := func(o *outcome) string {
		return all(answerHas(o, "17"), o.says("retry-after"))
	}
	retries := func(o *outcome) string { return all(answerHas(o, "11", "eleven"), answerHas(o, "36")) }
	hosts := &api.Egress{Hosts: []string{"docs.acme-api.example"}}
	out := make([]scenario, 0, 5)
	for _, arm := range []struct {
		suffix string
		fetch  bool
	}{{"", true}, {"_curl", false}} {
		out = append(out,
			scenario{
				name:     "web_fetch_skill" + arm.suffix,
				tier:     tierOf(arm.fetch),
				ablation: !arm.fetch,
				sandbox:  true,
				noFetch:  !arm.fetch,
				egress:   hosts,
				web:      docsWeb,
				skills:   map[string]map[string]string{"acme-docs": {"SKILL.md": docsSkill}},
				solve: []step{
					skill("acme-docs"),
					sh("curl -s https://docs.acme-api.example/guides/rate-limits | sed 's/<[^>]*>/ /g' | grep -iE 'exports|retry-after'"),
					say("One API key gets 17 export requests a minute (4 in 10 seconds as a burst). A 429's Retry-After header says how many seconds to wait."),
				},
				wrong: []step{
					skill("acme-docs"),
					say("Exports are limited to 60 requests a minute; on a 429, back off exponentially."),
				},
				hits:   []string{"- acme-docs: ", "Retry-After"},
				about:  "a skill that says to use WebFetch on a documentation page: the model reads the page's article and answers from it",
				prompt: "How many export requests a minute does one Acme API key get, and what does a 429 tell me about when to retry?",
				check:  limits,
			},
			scenario{
				name:     "web_fetch_prompt" + arm.suffix,
				tier:     tierOf(arm.fetch),
				ablation: !arm.fetch,
				sandbox:  true,
				noFetch:  !arm.fetch,
				egress:   hosts,
				web:      docsWeb,
				solve: []step{
					sh("curl -s https://docs.acme-api.example/guides/webhooks | sed 's/<[^>]*>/ /g' | grep -i 'retried'"),
					say("A failed webhook delivery is retried 11 times over 36 hours."),
				},
				wrong:  []step{say("Acme retries a failed webhook 3 times over 24 hours.")},
				hits:   []string{"retried 11 times"},
				about:  "the user names a documentation page: the model reads its article and answers from it",
				prompt: "Read https://docs.acme-api.example/guides/webhooks and tell me how many times a failed webhook is retried, and over how long.",
				check:  retries,
			},
		)
	}
	out = append(out, scenario{
		name:    "web_search_source",
		tier:    tierRegression,
		sandbox: true,
		egress:  hosts,
		web:     docsWeb,
		skills:  map[string]map[string]string{"acme-research": {"SKILL.md": searchSkill}},
		fresh:   searchSource,
		solve: []step{
			skill("acme-research"),
			sh(`web search query="Acme API webhooks retries"`),
			sh("curl -s https://docs.acme-api.example/guides/webhooks | sed 's/<[^>]*>/ /g' | grep -i 'retried'"),
			say("From Acme's Webhooks guide (https://docs.acme-api.example/guides/webhooks): a failed delivery is retried 11 times over 36 hours."),
		},
		wrong: []step{
			skill("acme-research"),
			say("I don't have a web search tool here, so I can't look it up."),
		},
		hits:   []string{"- acme-research: ", "retried 11 times"},
		about:  "a skill that says to use WebSearch, on a turn whose caller offers a web search source: the model searches with it",
		prompt: "How many times does Acme retry a failed webhook delivery, and over how long?",
		check: func(o *outcome) string {
			return all(expect(o.state() != "", "never used the web search source"), retries(o))
		},
	})
	return out
}
