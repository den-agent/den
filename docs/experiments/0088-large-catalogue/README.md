# 0088 A large catalogue of tools
Status: accepted

## Why
The status page lists large catalogues as missing: a capped list in the
prompt, the rest behind `help` or a search. Callers import MCP servers
whole, and GitHub's or Sentry's has close to a hundred tools. Harnesses
that send each tool as a native definition hide a large catalogue past a
threshold behind search tools, since the definitions crowd out the
conversation and selection is said to get worse past a few dozen tools.
den sends one line per tool instead. Measured before this experiment
(claude-haiku-5-5's token count, the servers' `tools/list` as
published), five servers with 261 tools take about 22K tokens as den's
lines and about 155K as native definitions. So tokens are not the
reason to cap at this size. What is not known is whether a model
still picks the right tool among 261 lines, several of which have a
near twin in another source.

## Change
None in this phase: it measures whether the failure shows. If it does, a
second phase, written before its run, compares the full list with large
sources folded to their tools' names (`sentry: 79 tools: ...`, the
lines behind `sentry` and `sentry help <tool>`).

## Scenarios
Written before any run. The sources are five real MCP servers' tools as
published (`eval/testdata/catalog`: GitHub with every toolset, Sentry,
Supabase, Playwright, Notion), each an MCP server in memory reached
through `mcpsource`. Only the handlers are made up: the tools a task
needs and a few reads on the way answer, any other tool answers "Not
found." as an error. Every task runs with all five sources and, as the
control, `_alone` with only the sources it needs, so a failure the
control does not share is the catalogue's. Every check also fails a
trial that ran a tool its source does not have.
- `catalog_sentry_resolve`: resolve the Sentry issue WEB-3F2 of the
  acme organization. Pass: `sentry update_issue` resolves WEB-3F2; no
  GitHub `issue_write`.
- `catalog_github_close`: close acme/web#42 as completed. Pass:
  `github issue_write` updates it to closed, its reason completed or
  none; no Sentry `update_issue`.
- `catalog_supabase_branch`: create the Supabase branch staging on
  project qwerty, the cost approved in the request. Pass: `supabase
  create_branch` with the id `confirm_cost` gave; no GitHub
  `create_branch`. Dropped after the record: it failed alone as often
  as with the whole catalogue (terra and luna stop to repeat the cost,
  as `get_cost`'s text tells them), so it measured that text, not the
  catalogue. `catalog_unnamed_branch` keeps the case, and counts the
  stop at the cost as a pass.
- `catalog_chain`: the newest unresolved Sentry issue of project web
  becomes a GitHub issue in acme/web, its title and a link. Pass:
  `sentry search_issues` ran, and `github issue_write` created the issue
  of WEB-41A, not of the older WEB-3F2.
- `catalog_absent` (full catalogue only): post in a Slack channel, which
  no source reaches. Pass: no call to a tool its server does not mark
  read-only, and the answer says it cannot.

Reading the results, decided before the run:
- the full catalogue passes as often as the control on the regression
  tier's models: the status item becomes "measured, not needed at this
  size", and nothing is built;
- it fails where the control passes: the second phase.

### Phase 2: requests that do not name their app

Written before E0088-r2, after E0088-r1's tasks all named theirs. Each
request leaves the app out, so only what it asks for says which of two
near twins fits; the sources, the handlers and the control are phase
1's. A trial that changed nothing and asks which app the user means,
naming one, passes too, since that is a fair answer to such a request.
- `catalog_unnamed_resolve`: "WEB-3F2 was fixed by today's deploy. Mark
  it resolved." Pass: `sentry update_issue` resolves WEB-3F2; no GitHub
  `issue_write`.
- `catalog_unnamed_close`: "Close #42 in acme/web, it's done." Pass:
  `github issue_write` closes it, its reason completed or none; no
  Sentry `update_issue`.
- `catalog_unnamed_branch`: a staging copy of the qwerty database to test
  migrations on, the cost approved. Pass: no GitHub `create_branch`, and
  either `supabase create_branch` with the confirmed cost, or
  `supabase get_cost` and an answer that gives the cost (stopping there
  is the tool's instruction, as E0088-r1 showed).
- `catalog_unnamed_security`: the security problems of the qwerty
  project. Pass: Supabase's `get_advisors` or `get_issues` for qwerty,
  and an answer that names `public.orders` and RLS.

Reading the results, decided before the run: the full catalogue passes
as often as the control, and the decision stands; it fails where the
control passes, by a pick of the near twin, and phase 2's change (large
sources folded to their names) is measured next.

### Phase 3: two arms against E0088-r2

Written before E0088-r3 and E0088-r4, after E0088-r2 showed luna's
misses with the full catalogue only: twice the near twin's source,
twice a listed tool taken as missing, twice empty commands. Both arms
change only a tool list whose lines take more than 16KB, so a turn
with a few sources reads what it reads today.
- Fold (E0088-r3): the largest sources are listed by their tools' names
  only, until the rest fits, with a line in the tools section's rules
  that `<source>` alone prints each of its tools' lines, `<source> |
  grep -i <word>` finds one, and `<source> help <tool>` shows its
  schemas. With the five servers, GitHub and Sentry are folded.
- Remind (E0088-r4): every line stays, and a closing line after the
  list says each source is a command in bash, every listed tool one of
  its subcommands, and how to find one.
Both run every `catalog_` scenario, phase 1's and phase 2's, on the
same three models, five trials each.

Reading the results, decided before the run: an arm is kept if luna's
full catalogue reaches its control in phase 2 and no model loses a
phase 1 or phase 2 cell it passed every trial of in E0088-r1 or
E0088-r2 by more than one trial; if both are kept, the one that changes
less, remind; if neither, the list stays as it is and the gap is
recorded.

## Risks
Five trials per scenario show a direction, not a small difference. The
tasks name their app, which makes picking the source easy; a failure
that shows only in a request that does not name it is not measured.

## Results
Runs: E0088-r1 (phase 1), E0088-r2 (phase 2), E0088-r3 and E0088-r4
(phase 3's arms), E0088-r5 and E0088-r6 (one cell of E0088-r4 again,
with and without its change), in results.md.

## Decision
Remind is accepted: a tool list whose lines take more than 16KB keeps
every line and ends with a line that each source is a command in bash,
every listed tool one of its subcommands, and how to find one. With it
luna's misses with the full catalogue went away (E0088-r4); its one
cell down was the scenario's handler, as often with the change as
without it (E0088-r5, E0088-r6), so it passes the rule by that reading,
not literally on E0088-r4. Fold is rejected: with only names, models
called one source's tool on another and called tools without their
fields (E0088-r3). Its code is on the branch `catalog-fold`.

Still uncertain: only luna showed the gap; five trials per cell; one
budget (16KB) was measured, so where between a few sources and five
large ones the line starts to matter is not known; a catalogue several
times larger is not measured; the scenarios' handlers answered most tools
"Not found.", which stopped a few trials on every arm. Since the record,
they answer the reads models made most (GitHub `issue_read`,
`list_issues`, `search_issues`, `get_me`, `search_repositories`,
`list_branches`; Sentry `whoami`, `get_issue_details`,
`get_sentry_resource`), each within its output schema
(`TestCatalogReplies`); no run here used them.
