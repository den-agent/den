# 0088 A large catalogue of tools
Status: rejected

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
  `create_branch`.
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

## Risks
Five trials per scenario show a direction, not a small difference. The
tasks name their app, which makes picking the source easy; a failure
that shows only in a request that does not name it is not measured.

## Results
Runs: E0088-r1, in results.md. The full catalogue against the sources
a task needs, on the regression tier's models.

## Decision
Rejected by its own rule: nothing is built. In E0088-r1 no trial picked
a near twin in another source or ran a tool that does not exist, and the
full catalogue's misses are the control's too (the Supabase task, where
models stop to confirm a cost as the tool tells them) or not about which
tool (luna once ran nothing, once wrote before it read). The status item
becomes measured at this size.

Still uncertain: in E0089-r1, a run of the same scenarios, luna once
did not take a listed source for a command with the full catalogue,
which no other trial showed; every task names its app; five trials per scenario; 261
tools in five sources, so a catalogue several times larger (a gateway
that offers thousands) is not measured, and there folding a source to
its names, then a search, is where to start.
