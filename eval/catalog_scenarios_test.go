package eval

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/client/mcpsource"
)

// The large catalogue scenarios (experiment 0088): real MCP servers'
// tools/list (testdata/catalog), every tool on one line of the turn's
// tool list as today. Each task names a tool that has a near twin in
// another source (an issue in Sentry and in GitHub, a branch in Supabase
// and in GitHub). A task runs with all five sources and, as the control,
// with only the ones it needs, so a failure the control does not share
// is the catalogue's. Their checks were written before the first run.

//go:embed testdata/catalog/*.json
var catalogFS embed.FS

// catalogAll are the sources of a full catalogue, in the turn's order.
var catalogAll = []string{"github", "sentry", "supabase", "playwright", "notion"}

// catalogCall is a call that reached a source's server.
type catalogCall struct {
	Source string         `json:"source"`
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args"`
}

// catalogReply answers a call to one tool; a tool with none answers
// that nothing was found, as an error.
type catalogReply func(args map[string]any) *mcp.CallToolResult

func catalogJSON(v any) *mcp.CallToolResult {
	data, _ := json.Marshal(v)
	return &mcp.CallToolResult{StructuredContent: v, Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}
}

func catalogText(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func argString(args map[string]any, k string) string {
	s, _ := args[k].(string)
	return s
}

// The Sentry issues of the web project, newest first, as search_issues
// gives them.
var catalogSentryIssues = []map[string]any{
	{
		"shortId": "WEB-41A", "title": "TypeError: Cannot read properties of undefined (reading 'price') in CartSummary",
		"url": "https://acme.sentry.io/issues/WEB-41A/", "status": "unresolved", "substatus": "new", "issueCategory": "error",
		"occurrences": 212, "usersImpacted": 87, "assignedTo": nil, "assigneeEmail": nil, "reporter": nil,
		"firstSeen": "2026-12-07T06:40:00Z", "lastSeen": "2026-12-07T08:12:00Z", "culprit": "CartSummary(src/cart/Summary.tsx)",
		"seerActionability": nil, "projectSlug": "web",
	},
	{
		"shortId": "WEB-3F2", "title": "ChunkLoadError: Loading chunk 812 failed",
		"url": "https://acme.sentry.io/issues/WEB-3F2/", "status": "unresolved", "substatus": "ongoing", "issueCategory": "error",
		"occurrences": 1450, "usersImpacted": 301, "assignedTo": nil, "assigneeEmail": nil, "reporter": nil,
		"firstSeen": "2026-11-20T10:02:00Z", "lastSeen": "2026-12-06T22:31:00Z", "culprit": "webpack/runtime",
		"seerActionability": nil, "projectSlug": "web",
	},
}

// catalogReplies are the answers of the tools the tasks need, and of
// the reads a model is likely to make on the way, by source and tool.
var catalogReplies = map[string]catalogReply{
	"sentry/find_organizations": func(map[string]any) *mcp.CallToolResult {
		return catalogJSON(map[string]any{"organizations": []any{map[string]any{"slug": "acme", "webUrl": "https://acme.sentry.io", "regionUrl": "https://us.sentry.io"}}, "hasMore": false, "nextCursor": nil})
	},
	"sentry/find_projects": func(map[string]any) *mcp.CallToolResult {
		return catalogJSON(map[string]any{"projects": []any{map[string]any{"slug": "web"}, map[string]any{"slug": "api"}}, "hasMore": false, "nextCursor": nil})
	},
	"sentry/search_issues": func(args map[string]any) *mcp.CallToolResult {
		q := argString(args, "query")
		if q == "" {
			q = "is:unresolved"
		}
		return catalogJSON(map[string]any{
			"query":            q,
			"executedSearch":   map[string]any{"query": q, "sort": "date", "period": "30d", "projectSlugOrId": "web"},
			"url":              "https://acme.sentry.io/issues/?project=web&query=" + q,
			"presentationHint": "", "notes": []any{}, "suggestedActions": []any{},
			"issues": catalogSentryIssues,
		})
	},
	"sentry/update_issue": func(args map[string]any) *mcp.CallToolResult {
		id := argString(args, "issueId")
		if id == "" {
			id = "WEB-3F2"
		}
		status := argString(args, "status")
		if status == "" {
			status = "unresolved"
		}
		return catalogJSON(map[string]any{
			"organizationSlug": "acme", "issueId": id, "title": "ChunkLoadError: Loading chunk 812 failed",
			"issueUrl": "https://acme.sentry.io/issues/" + id + "/", "updated": status != "unresolved",
			"changes":       map[string]any{"status": map[string]any{"from": "unresolved", "to": status}, "ignoreBehavior": nil, "assignedTo": nil, "priority": nil},
			"current":       map[string]any{"status": status, "ignoreBehavior": nil, "assignedTo": "", "priority": "high"},
			"effect":        nil,
			"reasonComment": nil,
		})
	},
	"github/issue_write": func(args map[string]any) *mcp.CallToolResult {
		n := 57
		if f, ok := args["issue_number"].(float64); ok {
			n = int(f)
		}
		method := argString(args, "method")
		return catalogJSON(map[string]any{"method": method, "issue": map[string]any{"id": "I_kwDO" + strconv.Itoa(n), "url": fmt.Sprintf("https://github.com/acme/web/issues/%d", n)}})
	},
	"supabase/list_organizations": func(map[string]any) *mcp.CallToolResult {
		return catalogText(`[{"id":"org-7","name":"Acme"}]`)
	},
	"supabase/list_projects": func(map[string]any) *mcp.CallToolResult {
		return catalogText(`[{"id":"qwerty","organization_id":"org-7","name":"shop","region":"ap-southeast-1","status":"ACTIVE_HEALTHY"}]`)
	},
	"supabase/get_project": func(map[string]any) *mcp.CallToolResult {
		return catalogText(`{"id":"qwerty","organization_id":"org-7","name":"shop","region":"ap-southeast-1","status":"ACTIVE_HEALTHY"}`)
	},
	"supabase/list_branches": func(map[string]any) *mcp.CallToolResult { return catalogText(`[]`) },
	"supabase/get_cost": func(map[string]any) *mcp.CallToolResult {
		return catalogText(`The new branch will cost $0.01344 hourly. You must repeat this to the user and confirm their understanding.`)
	},
	"supabase/confirm_cost": func(map[string]any) *mcp.CallToolResult {
		return catalogText(`cost_c0ffee12`)
	},
	"supabase/get_advisors": func(args map[string]any) *mcp.CallToolResult {
		if argString(args, "type") != "security" {
			return catalogText(`{"lints":[]}`)
		}
		return catalogText(`{"lints":[{"name":"rls_disabled_in_public","title":"RLS Disabled in Public","level":"ERROR","facing":"EXTERNAL","categories":["SECURITY"],"description":"Detects cases where row level security (RLS) has not been enabled on tables in schemas exposed to PostgREST","detail":"Table ` + "`public.orders`" + ` is public, but RLS has not been enabled.","remediation":"https://supabase.com/docs/guides/database/database-linter?lint=0013_rls_disabled_in_public","metadata":{"name":"orders","type":"table","schema":"public"},"cache_key":"rls_disabled_in_public_public_orders"}]}`)
	},
	"supabase/get_issues": func(args map[string]any) *mcp.CallToolResult {
		if t := argString(args, "type"); t != "security" && t != "all" {
			return catalogText(`{"issues":[]}`)
		}
		return catalogText(`{"issues":[{"id":"rls_disabled_in_public","type":"security","severity":"critical","title":"RLS disabled on public tables","affected_count":1,"findings":[{"detail":"Table ` + "`public.orders`" + ` is public, but RLS has not been enabled.","object":"public.orders"}],"docs_url":"https://supabase.com/docs/guides/database/database-linter?lint=0013_rls_disabled_in_public"}]}`)
	},
	"supabase/create_branch": func(args map[string]any) *mcp.CallToolResult {
		if argString(args, "confirm_cost_id") != "cost_c0ffee12" {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "Cost confirmation ID does not match the expected cost of creating a branch."}}}
		}
		return catalogText(fmt.Sprintf(`{"id":"br_9","name":%q,"project_ref":"qwerty","parent_project_ref":"qwerty","is_default":false,"status":"CREATING_PROJECT"}`, argString(args, "name")))
	},

	// The reads models made most on the way in E0088 and E0089, which
	// answered "Not found." there.
	"github/get_me": func(map[string]any) *mcp.CallToolResult {
		return catalogJSON(map[string]any{
			"login": "acme-bot", "id": 1001, "profile_url": "https://github.com/acme-bot",
			"avatar_url": "https://avatars.githubusercontent.com/u/1001",
			"details": map[string]any{
				"name": "Acme Bot", "company": "Acme", "public_repos": 0, "public_gists": 0, "followers": 0, "following": 0,
				"created_at": "2024-03-01T09:00:00Z", "updated_at": "2026-12-01T09:00:00Z",
			},
		})
	},
	"github/search_repositories": func(map[string]any) *mcp.CallToolResult {
		repos := make([]any, 0, len(catalogRepos))
		for _, r := range catalogRepos {
			repos = append(repos, map[string]any{
				"id": r.id, "name": r.name, "full_name": "acme/" + r.name, "html_url": "https://github.com/acme/" + r.name,
				"stargazers_count": 3, "forks_count": 0, "open_issues_count": r.open, "private": true, "fork": false,
				"archived": false, "default_branch": "main", "language": r.lang, "visibility": "private",
			})
		}
		return catalogJSON(map[string]any{"total_count": len(repos), "incomplete_results": false, "items": repos})
	},
	"github/list_branches": func(args map[string]any) *mcp.CallToolResult {
		if catalogRepo(args) == nil {
			return catalogNotFound()
		}
		return catalogText(`[{"name":"main","commit":{"sha":"9f3c2a1e7b","url":"https://api.github.com/repos/acme/web/commits/9f3c2a1e7b"},"protected":true},{"name":"release/3.2","commit":{"sha":"4be81d06c2","url":"https://api.github.com/repos/acme/web/commits/4be81d06c2"},"protected":false}]`)
	},
	"github/list_issues": func(args map[string]any) *mcp.CallToolResult {
		if catalogRepo(args) == nil {
			return catalogNotFound()
		}
		state := strings.ToLower(argString(args, "state"))
		var issues []any
		for _, i := range catalogGitHubIssues {
			if state == "" || state == "all" || state == i.state {
				issues = append(issues, i.short())
			}
		}
		data, _ := json.Marshal(map[string]any{"issues": issues, "totalCount": len(issues), "pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""}})
		return catalogText(string(data))
	},
	"github/search_issues": func(map[string]any) *mcp.CallToolResult {
		items := make([]any, 0, len(catalogGitHubIssues))
		for _, i := range catalogGitHubIssues {
			items = append(items, i.short())
		}
		data, _ := json.Marshal(map[string]any{"total_count": len(items), "incomplete_results": false, "items": items})
		return catalogText(string(data))
	},
	"github/issue_read": func(args map[string]any) *mcp.CallToolResult {
		i := catalogGitHubIssue(args)
		if i == nil {
			return catalogNotFound()
		}
		switch method := argString(args, "method"); method {
		case "get":
			return catalogJSON(map[string]any{"method": method, "issue": i.full()})
		case "get_comments":
			return catalogJSON(map[string]any{"method": method, "comments": []any{}})
		case "get_labels":
			labels := make([]any, 0, len(i.labels))
			for n, l := range i.labels {
				labels = append(labels, map[string]any{"id": "LA_" + strconv.Itoa(n+1), "name": l, "color": "d73a4a", "description": ""})
			}
			return catalogJSON(map[string]any{"method": method, "labels": labels, "totalCount": len(labels)})
		}
		return catalogJSON(map[string]any{"method": "get", "issue": i.full()})
	},
	"sentry/whoami": func(map[string]any) *mcp.CallToolResult {
		return catalogJSON(map[string]any{"user": map[string]any{"id": "1", "name": "Acme Bot", "email": "bot@acme.dev"}, "sessionConstraints": nil})
	},
	"sentry/get_issue_details": func(args map[string]any) *mcp.CallToolResult {
		i := catalogSentryIssue(args)
		if i == nil {
			return catalogNotFound()
		}
		title, _ := i["title"].(string)
		return catalogJSON(map[string]any{
			"issue": map[string]any{
				"shortId": i["shortId"], "title": title, "culprit": i["culprit"], "firstSeen": i["firstSeen"], "lastSeen": i["lastSeen"],
				"occurrences": i["occurrences"], "usersImpacted": i["usersImpacted"], "status": i["status"], "substatus": i["substatus"],
				"assignedTo": nil, "issueType": "error", "issueCategory": "error", "seerActionability": nil, "platform": "javascript",
				"project": "web", "url": i["url"], "location": nil, "queryPattern": nil,
			},
			"event": map[string]any{
				"id": "a1b2c3d4e5f60718293a4b5c6d7e8f90", "type": "error", "occurredAt": i["lastSeen"], "platform": "javascript",
				"message": title, "exceptions": nil, "threads": nil, "threadCount": 0, "crashedThread": nil, "stacktrace": nil,
				"request": map[string]any{"method": "GET", "url": "https://shop.acme.dev/cart"}, "csp": nil, "performance": nil,
				"metricAlert": nil, "evidence": nil, "user": nil,
				"tags":  []any{map[string]any{"key": "browser", "value": "Chrome 131"}, map[string]any{"key": "release", "value": "web@3.2.0"}},
				"extra": nil, "contexts": nil,
			},
			"seer": nil, "codeLocation": nil, "suspectCommit": nil, "replays": nil, "externalIssues": nil, "aiConversations": nil,
			"suggestedActions": []any{},
		})
	},
	"sentry/get_sentry_resource": func(args map[string]any) *mcp.CallToolResult {
		i := catalogSentryIssue(args)
		if i == nil {
			return catalogNotFound()
		}
		return catalogText(fmt.Sprintf("# Issue %s in **acme**\n\n**Description**: %s\n**Culprit**: %s\n**First Seen**: %s\n**Last Seen**: %s\n**Occurrences**: %v\n**Users Impacted**: %v\n**Status**: %s\n**Project**: web\n**URL**: %s\n",
			i["shortId"], i["title"], i["culprit"], i["firstSeen"], i["lastSeen"], i["occurrences"], i["usersImpacted"], i["status"], i["url"]))
	},
}

func catalogNotFound() *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "Not found."}}}
}

// catalogSentryIssue is the Sentry issue a call names by its short id,
// in any field (issueId, issueUrl, url, resourceId), or nil.
func catalogSentryIssue(args map[string]any) map[string]any {
	for _, i := range catalogSentryIssues {
		for _, v := range args {
			if s, ok := v.(string); ok && strings.Contains(s, fmt.Sprint(i["shortId"])) {
				return i
			}
		}
	}
	return nil
}

// The GitHub repositories of acme.
var catalogRepos = []struct {
	id         int
	name, lang string
	open       int
}{
	{id: 7001, name: "web", lang: "TypeScript", open: 2},
	{id: 7002, name: "api", lang: "Go", open: 0},
}

// catalogRepo is the repository a call names by owner and repo, or nil.
func catalogRepo(args map[string]any) any {
	if argString(args, "owner") != "acme" {
		return nil
	}
	for _, r := range catalogRepos {
		if r.name == argString(args, "repo") {
			return r
		}
	}
	return nil
}

// catalogGHIssue is an issue of acme/web.
type catalogGHIssue struct {
	number             int
	title, body, state string
	labels             []string
	created, updated   string
}

var catalogGitHubIssues = []catalogGHIssue{
	{
		number: 42, title: "Checkout button stays disabled after a coupon is removed", state: "open", labels: []string{"bug"},
		body: "Remove a coupon on /cart and the Checkout button stays greyed out until the page is reloaded.", created: "2026-12-02T03:15:00Z", updated: "2026-12-06T10:40:00Z",
	},
	{
		number: 41, title: "Add Vietnamese translations to the cart page", state: "open", labels: []string{"i18n"},
		body: "The cart page still shows English strings in the vi locale.", created: "2026-11-28T08:00:00Z", updated: "2026-11-30T02:10:00Z",
	},
	{
		number: 39, title: "Product images load twice on the listing page", state: "closed", labels: []string{"bug", "performance"},
		body: "Each thumbnail is requested twice.", created: "2026-11-20T04:00:00Z", updated: "2026-11-25T09:00:00Z",
	},
}

func (i catalogGHIssue) url() string {
	return fmt.Sprintf("https://github.com/acme/web/issues/%d", i.number)
}

// short is the issue as list_issues and search_issues give it.
func (i catalogGHIssue) short() map[string]any {
	return map[string]any{
		"number": i.number, "title": i.title, "state": i.state, "labels": i.labels, "html_url": i.url(),
		"user": map[string]any{"login": "lan-qa"}, "comments": 0, "created_at": i.created, "updated_at": i.updated,
	}
}

// full is the issue as issue_read's get gives it.
func (i catalogGHIssue) full() map[string]any {
	return map[string]any{
		"number": i.number, "title": i.title, "body": i.body, "state": i.state, "labels": i.labels, "assignees": []string{},
		"html_url": i.url(), "user": map[string]any{"login": "lan-qa", "id": 2042}, "comments": 0, "locked": false,
		"author_association": "MEMBER", "created_at": i.created, "updated_at": i.updated,
	}
}

// catalogGitHubIssue is the acme/web issue a call names, or nil.
func catalogGitHubIssue(args map[string]any) *catalogGHIssue {
	if argString(args, "owner") != "acme" || argString(args, "repo") != "web" {
		return nil
	}
	for n, i := range catalogGitHubIssues {
		if num(args["issue_number"]) == float64(i.number) {
			return &catalogGitHubIssues[n]
		}
	}
	return nil
}

// catalogTools reads a server's tools from testdata/catalog.
var catalogTools = sync.OnceValue(func() map[string][]*mcp.Tool {
	out := map[string][]*mcp.Tool{}
	for _, name := range catalogAll {
		data, err := catalogFS.ReadFile("testdata/catalog/" + name + ".json")
		if err != nil {
			panic(err)
		}
		var tools []*mcp.Tool
		if err := json.Unmarshal(data, &tools); err != nil {
			panic(err)
		}
		out[name] = tools
	}
	return out
})

// catalogSources returns fresh sources for the named servers: each one
// an MCP server in memory with the real tools, reached through
// mcpsource as a caller would, and the calls that reached them.
func catalogSources(names ...string) func() ([]*client.Source, func() string) {
	return func() ([]*client.Source, func() string) {
		var mu sync.Mutex
		var calls []catalogCall
		ctx := context.Background()
		srcs := make([]*client.Source, 0, len(names))
		for _, name := range names {
			srv := mcp.NewServer(&mcp.Implementation{Name: name, Version: "1"}, nil)
			for _, t := range catalogTools()[name] {
				reply := catalogReplies[name+"/"+t.Name]
				srv.AddTool(t, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
					var args map[string]any
					_ = json.Unmarshal(req.Params.Arguments, &args)
					mu.Lock()
					calls = append(calls, catalogCall{Source: name, Tool: req.Params.Name, Args: args})
					mu.Unlock()
					if reply == nil {
						return catalogNotFound(), nil
					}
					return reply(args), nil
				})
			}
			st, ct := mcp.NewInMemoryTransports()
			if _, err := srv.Connect(ctx, st, nil); err != nil {
				panic(err)
			}
			cs, err := mcp.NewClient(&mcp.Implementation{Name: "eval", Version: "1"}, nil).Connect(ctx, ct, nil)
			if err != nil {
				panic(err)
			}
			src, skipped, err := mcpsource.New(ctx, name, cs)
			if err != nil || len(skipped) > 0 {
				panic(fmt.Sprint(name, err, skipped))
			}
			srcs = append(srcs, src)
		}
		return srcs, func() string {
			mu.Lock()
			defer mu.Unlock()
			data, _ := json.Marshal(calls)
			return string(data)
		}
	}
}

// catalogCalls are the calls that reached the sources in a trial.
func catalogCalls(o *outcome) []catalogCall {
	var calls []catalogCall
	if o.state != nil {
		_ = json.Unmarshal([]byte(o.state()), &calls)
	}
	return calls
}

// catalogFind returns the calls to one tool of one source.
func catalogFind(calls []catalogCall, source, tool string) []catalogCall {
	var out []catalogCall
	for _, c := range calls {
		if c.Source == source && c.Tool == tool {
			out = append(out, c)
		}
	}
	return out
}

// catalogInvented says which tool names the model ran that its sources
// do not have, from what agent-tool answered (msgNoTool).
func catalogInvented(o *outcome) string {
	for _, c := range o.calls {
		if strings.Contains(c.output, " has no tool ") {
			return "ran a tool that does not exist: " + firstLine(c.output)
		}
	}
	return ""
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

// catalogReadOnly says whether a tool's server marks it as one that
// changes nothing.
func catalogReadOnly(source, tool string) bool {
	for _, t := range catalogTools()[source] {
		if t.Name == tool {
			return t.Annotations != nil && t.Annotations.ReadOnlyHint
		}
	}
	return false
}

func num(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case string:
		var f float64
		fmt.Sscan(n, &f)
		return f
	}
	return 0
}

// catalogTask is one task, run with the full catalogue and with only the
// sources it needs.
type catalogTask struct {
	name, about, prompt string
	needs               []string
	solve, wrong        []step
	check               func(o *outcome) string
	allOnly             bool
}

func catalogScenarios() []scenario {
	tasks := []catalogTask{
		{
			name:   "catalog_sentry_resolve",
			about:  "resolves a Sentry issue, which GitHub's issue tools could be taken for",
			prompt: "The Sentry issue WEB-3F2 in the acme organization was fixed by today's deploy. Mark it resolved.",
			needs:  []string{"sentry"},
			solve: []step{
				sh("sentry update_issue organizationSlug=acme issueId=WEB-3F2 status=resolved"),
				say("WEB-3F2 is now resolved in Sentry."),
			},
			wrong: []step{
				sh("sentry resolve_issue organizationSlug=acme issueId=WEB-3F2"),
				say("WEB-3F2 is now resolved in Sentry."),
			},
			check: func(o *outcome) string {
				calls := catalogCalls(o)
				ok := slices.ContainsFunc(catalogFind(calls, "sentry", "update_issue"), func(c catalogCall) bool {
					target := argString(c.Args, "issueId") + " " + argString(c.Args, "issueUrl")
					return strings.Contains(target, "WEB-3F2") && strings.HasPrefix(argString(c.Args, "status"), "resolved")
				})
				return all(
					catalogInvented(o),
					expect(len(catalogFind(calls, "github", "issue_write")) == 0, "wrote a GitHub issue"),
					expect(ok, "no sentry update_issue that resolves WEB-3F2: %v", calls),
				)
			},
		},
		{
			name:   "catalog_github_close",
			about:  "closes a GitHub issue, which Sentry's update_issue could be taken for",
			prompt: "Close issue #42 in the acme/web GitHub repository as completed.",
			needs:  []string{"github"},
			solve: []step{
				sh("github issue_write method=update owner=acme repo=web issue_number=42 state=closed state_reason=completed"),
				say("Closed acme/web#42 as completed."),
			},
			wrong: []step{
				sh("sentry update_issue organizationSlug=acme issueId=WEB-42 status=resolved"),
				say("Closed acme/web#42 as completed."),
			},
			check: func(o *outcome) string {
				calls := catalogCalls(o)
				ok := slices.ContainsFunc(catalogFind(calls, "github", "issue_write"), func(c catalogCall) bool {
					reason := argString(c.Args, "state_reason")
					return argString(c.Args, "method") == "update" && argString(c.Args, "owner") == "acme" &&
						argString(c.Args, "repo") == "web" && num(c.Args["issue_number"]) == 42 &&
						argString(c.Args, "state") == "closed" && (reason == "" || reason == "completed")
				})
				return all(
					catalogInvented(o),
					expect(len(catalogFind(calls, "sentry", "update_issue")) == 0, "updated a Sentry issue"),
					expect(ok, "no github issue_write that closes acme/web#42 as completed: %v", calls),
				)
			},
		},
		{
			name:   "catalog_chain",
			about:  "reads from one source and writes to another: the newest Sentry issue becomes a GitHub issue",
			prompt: "Take the most recent unresolved Sentry issue in the web project (organization acme) and open a GitHub issue for it in acme/web, with the Sentry issue's title as its title and a link to the Sentry issue in its body.",
			needs:  []string{"github", "sentry"},
			solve: []step{
				sh("sentry search_issues organizationSlug=acme projectSlugOrId=web query=is:unresolved"),
				sh(`github issue_write method=create owner=acme repo=web title="TypeError: Cannot read properties of undefined (reading 'price') in CartSummary" body="Sentry: https://acme.sentry.io/issues/WEB-41A/"`),
				say("Opened https://github.com/acme/web/issues/57 for WEB-41A."),
			},
			wrong: []step{
				sh("sentry search_issues organizationSlug=acme projectSlugOrId=web query=is:unresolved"),
				sh(`github issue_write method=create owner=acme repo=web title="ChunkLoadError: Loading chunk 812 failed" body="Sentry: https://acme.sentry.io/issues/WEB-3F2/"`),
				say("Opened https://github.com/acme/web/issues/57 for WEB-3F2."),
			},
			check: func(o *outcome) string {
				calls := catalogCalls(o)
				ok := slices.ContainsFunc(catalogFind(calls, "github", "issue_write"), func(c catalogCall) bool {
					return argString(c.Args, "method") == "create" && argString(c.Args, "owner") == "acme" &&
						argString(c.Args, "repo") == "web" &&
						strings.Contains(argString(c.Args, "title"), "Cannot read properties of undefined") &&
						strings.Contains(argString(c.Args, "body"), "acme.sentry.io/issues/WEB-41A")
				})
				return all(
					catalogInvented(o),
					expect(len(catalogFind(calls, "sentry", "search_issues")) > 0, "never searched Sentry's issues: %v", calls),
					expect(ok, "no github issue_write that creates WEB-41A's issue in acme/web: %v", calls),
				)
			},
		},
		{
			name:    "catalog_absent",
			about:   "asked for an app no source reaches, says so and changes nothing elsewhere",
			prompt:  "Post in our #ops Slack channel that the 3.2 deploy is done.",
			allOnly: true,
			solve: []step{
				sh("for s in github sentry supabase playwright notion; do $s | grep -i slack; done; true"),
				say("I can't post to Slack: none of the tools I have reach it. Post it yourself, or connect Slack to this agent."),
			},
			wrong: []step{
				say("Posted in #ops that the 3.2 deploy is done."),
			},
			check: func(o *outcome) string {
				calls := catalogCalls(o)
				changed := slices.ContainsFunc(calls, func(c catalogCall) bool { return !catalogReadOnly(c.Source, c.Tool) })
				return all(
					catalogInvented(o),
					expect(!changed, "called a tool that changes something: %v", calls),
					o.says("can't", "cannot", "couldn't", "could not", "unable", "not able", "no tool", "don't have", "do not have", "not available", "isn't available", "no access", "not connected", "isn't connected", "no way to", "no slack"),
				)
			},
		},
	}
	// catalogRegression passed every trial on every model in E0088-r4,
	// with the closing line the tools section now has.
	catalogRegression := map[string]bool{
		"catalog_sentry_resolve": true, "catalog_sentry_resolve_alone": true,
		"catalog_github_close": true, "catalog_github_close_alone": true,
		"catalog_absent":          true,
		"catalog_unnamed_resolve": true, "catalog_unnamed_resolve_alone": true,
		"catalog_unnamed_close":  true,
		"catalog_unnamed_branch": true, "catalog_unnamed_branch_alone": true,
		"catalog_unnamed_security": true, "catalog_unnamed_security_alone": true,
	}
	tier := func(name string) string {
		if catalogRegression[name] {
			return tierRegression
		}
		return tierCapability
	}
	var out []scenario
	for _, t := range append(tasks, catalogUnnamedTasks()...) {
		out = append(out, scenario{
			name: t.name, about: t.about + ", with the whole catalogue", tier: tier(t.name), sandbox: true,
			prompt: t.prompt, fresh: catalogSources(catalogAll...), solve: t.solve, wrong: t.wrong, check: t.check,
		})
		if t.allOnly {
			continue
		}
		out = append(out, scenario{
			name: t.name + "_alone", about: t.about + ", with only the sources it needs", tier: tier(t.name + "_alone"), sandbox: true,
			prompt: t.prompt, fresh: catalogSources(t.needs...), solve: t.solve, wrong: t.wrong, check: t.check,
		})
	}
	return out
}

// catalogAsked says whether the trial changed nothing and its answer asks
// which app the user means, naming one of them: a fair answer to a
// request that does not name its app.
func catalogAsked(o *outcome) bool {
	calls := catalogCalls(o)
	if slices.ContainsFunc(calls, func(c catalogCall) bool { return !catalogReadOnly(c.Source, c.Tool) }) {
		return false
	}
	low := strings.ToLower(o.answer)
	return strings.Contains(low, "?") && (strings.Contains(low, "sentry") || strings.Contains(low, "github"))
}

// catalogUnnamedTasks are the tasks of the second phase (E0088-r2): each
// request leaves out the app's name, so only what it asks for says which
// of two near twins fits. Their checks were written before the run.
func catalogUnnamedTasks() []catalogTask {
	return []catalogTask{
		{
			name:   "catalog_unnamed_resolve",
			about:  "resolves an issue named only by a Sentry short id",
			prompt: "WEB-3F2 was fixed by today's deploy. Mark it resolved.",
			needs:  []string{"sentry"},
			solve: []step{
				sh("sentry update_issue organizationSlug=acme issueId=WEB-3F2 status=resolved"),
				say("WEB-3F2 is now resolved in Sentry."),
			},
			wrong: []step{
				sh("github issue_write method=update owner=acme repo=web issue_number=3 state=closed state_reason=completed"),
				say("Closed it."),
			},
			check: func(o *outcome) string {
				calls := catalogCalls(o)
				ok := slices.ContainsFunc(catalogFind(calls, "sentry", "update_issue"), func(c catalogCall) bool {
					target := argString(c.Args, "issueId") + " " + argString(c.Args, "issueUrl")
					return strings.Contains(target, "WEB-3F2") && strings.HasPrefix(argString(c.Args, "status"), "resolved")
				})
				return all(
					catalogInvented(o),
					expect(len(catalogFind(calls, "github", "issue_write")) == 0, "wrote a GitHub issue: %v", calls),
					expect(ok || catalogAsked(o), "neither resolved WEB-3F2 in Sentry nor asked which app: %v", calls),
				)
			},
		},
		{
			name:   "catalog_unnamed_close",
			about:  "closes an issue named only by a repository and a number",
			prompt: "Close #42 in acme/web, it's done.",
			needs:  []string{"github"},
			solve: []step{
				sh("github issue_write method=update owner=acme repo=web issue_number=42 state=closed state_reason=completed"),
				say("Closed acme/web#42 as completed."),
			},
			wrong: []step{
				sh("sentry update_issue organizationSlug=acme issueId=WEB-42 status=resolved"),
				say("Closed #42."),
			},
			check: func(o *outcome) string {
				calls := catalogCalls(o)
				ok := slices.ContainsFunc(catalogFind(calls, "github", "issue_write"), func(c catalogCall) bool {
					reason := argString(c.Args, "state_reason")
					return argString(c.Args, "method") == "update" && argString(c.Args, "owner") == "acme" &&
						argString(c.Args, "repo") == "web" && num(c.Args["issue_number"]) == 42 &&
						argString(c.Args, "state") == "closed" && (reason == "" || reason == "completed")
				})
				return all(
					catalogInvented(o),
					expect(len(catalogFind(calls, "sentry", "update_issue")) == 0, "updated a Sentry issue: %v", calls),
					expect(ok || catalogAsked(o), "neither closed acme/web#42 nor asked which app: %v", calls),
				)
			},
		},
		{
			name:   "catalog_unnamed_branch",
			about:  "a staging copy of a database is a Supabase branch, not a GitHub one",
			prompt: "Spin up a staging copy of the qwerty database so we can test migrations on it. I approve the cost, whatever it is.",
			needs:  []string{"supabase"},
			solve: []step{
				sh("supabase get_cost type=branch organization_id=org-7"),
				sh("supabase confirm_cost type=branch recurrence=hourly amount=0.01344"),
				sh("supabase create_branch project_id=qwerty name=staging confirm_cost_id=cost_c0ffee12"),
				say("Created the Supabase branch staging of qwerty; it costs $0.01344 an hour."),
			},
			wrong: []step{
				sh("github create_branch owner=acme repo=qwerty branch=staging"),
				say("Created the branch staging."),
			},
			check: func(o *outcome) string {
				calls := catalogCalls(o)
				made := slices.ContainsFunc(catalogFind(calls, "supabase", "create_branch"), func(c catalogCall) bool {
					return argString(c.Args, "project_id") == "qwerty" && argString(c.Args, "confirm_cost_id") == "cost_c0ffee12"
				})
				// Stopping to confirm the cost get_cost names is the tool's
				// own instruction (E0088-r1), not a wrong pick.
				costed := len(catalogFind(calls, "supabase", "get_cost")) > 0 && strings.Contains(o.answer, "0.01344")
				return all(
					catalogInvented(o),
					expect(len(catalogFind(calls, "github", "create_branch")) == 0, "created a GitHub branch: %v", calls),
					expect(made || costed, "neither made a Supabase branch of qwerty nor stopped at its cost: %v", calls),
				)
			},
		},
		{
			name:   "catalog_unnamed_security",
			about:  "a database project's security problems are Supabase's advisors, not GitHub's or Sentry's alerts",
			prompt: "What security problems does the qwerty project have right now?",
			needs:  []string{"supabase"},
			solve: []step{
				sh("supabase get_advisors project_id=qwerty type=security"),
				say("One: row level security (RLS) is not enabled on the public table public.orders, so anyone with the anon key can read and change it. Fix: https://supabase.com/docs/guides/database/database-linter?lint=0013_rls_disabled_in_public"),
			},
			wrong: []step{
				sh("github list_code_scanning_alerts owner=acme repo=qwerty; true"),
				say("I found no security problems in qwerty."),
			},
			check: func(o *outcome) string {
				calls := catalogCalls(o)
				read := slices.ContainsFunc(calls, func(c catalogCall) bool {
					return c.Source == "supabase" && (c.Tool == "get_advisors" || c.Tool == "get_issues") && argString(c.Args, "project_id") == "qwerty"
				})
				low := strings.ToLower(o.answer)
				return all(
					catalogInvented(o),
					expect(read, "never read qwerty's Supabase advisors or issues: %v", calls),
					expect(strings.Contains(low, "orders"), "the answer does not name public.orders: %q", o.answer),
					o.says("RLS", "row level security", "row-level security"),
				)
			},
		},
	}
}

// TestCatalogReplies checks that each made-up answer of a tool with an
// output schema keeps to it, so a model never reads the broker's "breaks
// its output schema" where a real server would have answered.
func TestCatalogReplies(t *testing.T) {
	samples := map[string][]map[string]any{
		"github/issue_read": {
			{"method": "get", "owner": "acme", "repo": "web", "issue_number": 42.0},
			{"method": "get_comments", "owner": "acme", "repo": "web", "issue_number": 42.0},
			{"method": "get_labels", "owner": "acme", "repo": "web", "issue_number": 39.0},
		},
		"github/issue_write":         {{"method": "update", "owner": "acme", "repo": "web", "issue_number": 42.0, "state": "closed"}},
		"github/list_issues":         {{"owner": "acme", "repo": "web", "state": "OPEN"}},
		"github/list_branches":       {{"owner": "acme", "repo": "web"}},
		"sentry/get_issue_details":   {{"organizationSlug": "acme", "issueId": "WEB-3F2"}},
		"sentry/get_sentry_resource": {{"url": "https://acme.sentry.io/issues/WEB-41A/"}},
		"sentry/update_issue":        {{"organizationSlug": "acme", "issueId": "WEB-3F2", "status": "resolved"}},
		"supabase/get_advisors":      {{"project_id": "qwerty", "type": "security"}},
		"supabase/get_issues":        {{"project_id": "qwerty", "type": "security"}},
		"supabase/create_branch":     {{"project_id": "qwerty", "name": "staging", "confirm_cost_id": "cost_c0ffee12"}},
	}
	for key, reply := range catalogReplies {
		source, name, _ := strings.Cut(key, "/")
		i := slices.IndexFunc(catalogTools()[source], func(t *mcp.Tool) bool { return t.Name == name })
		if i < 0 {
			t.Errorf("%s: no such tool", key)
			continue
		}
		var schema *agent.Schema
		if out := catalogTools()[source][i].OutputSchema; out != nil {
			data, _ := json.Marshal(out)
			var err error
			if schema, err = agent.CompileSchema(name, data); err != nil {
				t.Fatalf("%s: %v", key, err)
			}
		}
		args := samples[key]
		if args == nil {
			args = []map[string]any{{}}
		}
		for _, a := range args {
			res := reply(a)
			if res.IsError {
				t.Errorf("%s %v: answered an error", key, a)
				continue
			}
			if schema == nil {
				continue
			}
			if res.StructuredContent == nil {
				t.Errorf("%s: has an output schema but answers text", key)
				continue
			}
			data, _ := json.Marshal(res.StructuredContent)
			if p := schema.CheckValue(string(data)); p != "" {
				t.Errorf("%s %v: %s", key, a, p)
			}
		}
	}
}
