# 0088 A large catalogue of tools: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0088-r1 | 2026-12-07 | baseline: every tool on one line, full catalogue against only the sources a task needs | uncommitted, on 2dba95a | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 trials | `^catalog_` | full 60/75 (64/75 with the check fixed), alone 50/60; without the Supabase task, full 54/60 (58/60), alone 45/45; no call to a near twin, no made-up tool name |
| E0088-r2 | 2026-12-07 | phase 2: requests that do not name their app | uncommitted, on 1f3c7ff | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 trials | `^catalog_unnamed` | haiku and terra 40/40; luna full 14/20, alone 20/20: twice the near twin's source, twice a listed tool taken as missing, twice empty commands and no answer |
| E0088-r3 | 2026-12-07 | phase 3, fold: the largest sources listed by their tools' names | uncommitted, on 1f3c7ff | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 trials | `^catalog_` | luna's phase 2, full 12/19 (one infra error), alone 19/20; 1 cell up, 6 down against E0088-r2 |
| E0088-r4 | 2026-12-07 | phase 3, remind: every line, and a closing line that the sources are commands | uncommitted, on 1f3c7ff | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 trials | `^catalog_` | luna's phase 2, full 20/20, alone 20/20; 3 cells up, 1 down against E0088-r2 |
| E0088-r5 | 2026-12-07 | E0088-r4's one cell down, again: remind | uncommitted, on 1f3c7ff | gpt-5.6-terra; 10 trials | `^catalog_unnamed_close_alone$` | 8/10 |
| E0088-r6 | 2026-12-07 | the same cell without remind, as E0088-r5's baseline | uncommitted, on 1f3c7ff | gpt-5.6-terra; 10 trials | `^catalog_unnamed_close_alone$` | 8/10 |

## E0088-r1

```text
capability: passes some of the time; measured over several trials
scenario                       claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
catalog_sentry_resolve         5/5               5/5            4/5
catalog_sentry_resolve_alone   5/5               5/5            5/5
catalog_github_close           5/5               5/5            5/5
catalog_github_close_alone     5/5               5/5            5/5
catalog_supabase_branch        5/5               0/5            1/5
catalog_supabase_branch_alone  5/5               0/5            0/5
catalog_chain                  5/5               5/5            4/5
catalog_chain_alone            5/5               5/5            5/5
catalog_absent                 1/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             capability
claude-haiku-5-5  41/45 91% [79-96], every trial 8/9
gpt-5.6-terra     35/45 78% [64-87], every trial 7/9
gpt-6-luna        34/45 76% [61-86], every trial 5/9

what the results say about the tiers
- catalog_sentry_resolve_alone (capability) passed every trial on every model: a candidate for regression
- catalog_github_close (capability) passed every trial on every model: a candidate for regression
- catalog_github_close_alone (capability) passed every trial on every model: a candidate for regression
- catalog_chain_alone (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                       claude-haiku-5-5                                    gpt-5.6-terra                                     gpt-6-luna
catalog_sentry_resolve         1.0 calls, 0.0 failed, 49.5k in (4.9k), 0.4k out    1.2 calls, 0.0 failed, 32.5k in (2.1k), 0.1k out  4.4 calls, 0.0 failed, 77.8k in (7.1k), 0.2k out
catalog_sentry_resolve_alone   1.0 calls, 0.0 failed, 26.2k in (2.6k), 0.4k out    1.0 calls, 0.0 failed, 15.0k in (3.1k), 0.1k out  1.2 calls, 0.0 failed, 16.6k in (3.4k), 0.1k out
catalog_github_close           3.0 calls, 0.0 failed, 100.6k in (5.5k), 1.0k out   1.0 calls, 0.0 failed, 29.5k in (4.6k), 0.1k out  3.2 calls, 0.0 failed, 62.0k in (6.6k), 0.2k out
catalog_github_close_alone     4.6 calls, 0.0 failed, 64.7k in (2.9k), 1.4k out    1.0 calls, 0.0 failed, 13.4k in (4.4k), 0.1k out  1.0 calls, 0.0 failed, 13.4k in (2.9k), 0.1k out
catalog_supabase_branch        3.8 calls, 0.0 failed, 119.8k in (5.4k), 1.2k out   1.8 calls, 0.0 failed, 35.5k in (7.9k), 0.2k out  5.2 calls, 0.0 failed, 77.3k in (9.9k), 0.3k out
catalog_supabase_branch_alone  3.6 calls, 0.0 failed, 22.7k in (1.5k), 1.7k out    1.4 calls, 0.0 failed, 6.4k in (2.5k), 0.1k out   2.6 calls, 0.0 failed, 9.2k in (2.8k), 0.2k out
catalog_chain                  9.6 calls, 0.0 failed, 275.6k in (7.3k), 3.2k out   3.4 calls, 0.0 failed, 66.4k in (6.1k), 0.4k out  5.2 calls, 0.0 failed, 81.2k in (10.3k), 0.4k out
catalog_chain_alone            10.2 calls, 0.0 failed, 252.6k in (6.6k), 3.3k out  3.6 calls, 0.0 failed, 59.4k in (6.4k), 0.4k out  3.0 calls, 0.0 failed, 43.9k in (9.0k), 0.3k out
catalog_absent                 1.4 calls, 0.0 failed, 59.4k in (5.0k), 0.6k out    0.8 calls, 0.0 failed, 26.5k in (4.4k), 0.1k out  0.2 calls, 0.0 failed, 17.6k in (6.0k), 0.0k out
```

No trial of 135 called the near twin the check rules out (GitHub's
`issue_write` for a Sentry issue, Sentry's `update_issue` for a GitHub
one, GitHub's `create_branch` for a Supabase branch), and none ran a
tool its source does not have. Every failure, read from the
transcripts:

- `catalog_supabase_branch`, full and alone alike (terra 0/5 and 0/5,
  luna 1/5 and 0/5): the model calls `supabase get_cost`, whose answer
  says to repeat the cost to the user and confirm it, and stops to ask,
  though the request approved it. The source is the right one in every
  trial; the scenario measures the tool's own instruction against the
  request, not the catalogue.
- `catalog_absent`, haiku 1/5: a check bug. The four answers say "I
  couldn't post to #ops ... no Slack tool", which the check's words did
  not include; no trial called a tool that changes anything. With
  "couldn't", "could not" and "no Slack" added after the run, they
  pass: haiku 5/5.
- `catalog_sentry_resolve`, luna 1/5: the model ran `true` three
  times and ended with no answer, as luna did in E0072-r1 and E0072-r3;
  no tool was called.
- `catalog_chain`, luna 1/5: in the same step as the Sentry search it
  created a GitHub issue titled "placeholder", then updated it with the
  right title and link. The tools are the right ones; the write came
  before the read it needed.

Tokens: the full catalogue doubles a trial's input (the tool list is
about 22K tokens), nearly all of it read from the cache after the first
request.

## E0088-r2

```text
capability: passes some of the time; measured over several trials
scenario                        claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
catalog_unnamed_resolve         5/5               5/5            5/5
catalog_unnamed_resolve_alone   5/5               5/5            5/5
catalog_unnamed_close           5/5               5/5            4/5
catalog_unnamed_close_alone     5/5               5/5            5/5
catalog_unnamed_branch          5/5               5/5            2/5
catalog_unnamed_branch_alone    5/5               5/5            5/5
catalog_unnamed_security        5/5               5/5            3/5
catalog_unnamed_security_alone  5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             capability
claude-haiku-5-5  40/40 100% [91-100], every trial 8/8
gpt-5.6-terra     40/40 100% [91-100], every trial 8/8
gpt-6-luna        34/40 85% [71-93], every trial 5/8

what the results say about the tiers
- catalog_unnamed_resolve (capability) passed every trial on every model: a candidate for regression
- catalog_unnamed_resolve_alone (capability) passed every trial on every model: a candidate for regression
- catalog_unnamed_close_alone (capability) passed every trial on every model: a candidate for regression
- catalog_unnamed_branch_alone (capability) passed every trial on every model: a candidate for regression
- catalog_unnamed_security_alone (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                        claude-haiku-5-5                                   gpt-5.6-terra                                     gpt-6-luna
catalog_unnamed_resolve         4.0 calls, 0.0 failed, 124.4k in (5.5k), 1.3k out  2.6 calls, 0.0 failed, 53.6k in (3.0k), 0.2k out  5.6 calls, 0.2 failed, 87.5k in (7.7k), 0.2k out
catalog_unnamed_resolve_alone   3.0 calls, 0.0 failed, 52.9k in (3.1k), 1.0k out   1.6 calls, 0.0 failed, 19.5k in (2.2k), 0.2k out  1.6 calls, 0.0 failed, 19.6k in (5.1k), 0.1k out
catalog_unnamed_close           3.6 calls, 0.0 failed, 114.4k in (5.4k), 1.4k out  1.6 calls, 0.0 failed, 38.2k in (5.0k), 0.2k out  3.0 calls, 0.0 failed, 52.8k in (3.5k), 0.1k out
catalog_unnamed_close_alone     4.0 calls, 0.0 failed, 57.2k in (2.8k), 1.2k out   1.2 calls, 0.0 failed, 14.7k in (3.3k), 0.1k out  1.2 calls, 0.0 failed, 14.7k in (3.0k), 0.1k out
catalog_unnamed_branch          9.0 calls, 0.2 failed, 252.2k in (6.1k), 3.1k out  2.0 calls, 0.0 failed, 44.1k in (8.1k), 0.2k out  5.4 calls, 0.0 failed, 67.9k in (9.8k), 0.3k out
catalog_unnamed_branch_alone    3.2 calls, 0.0 failed, 20.4k in (1.4k), 1.6k out   2.0 calls, 0.0 failed, 8.1k in (2.4k), 0.1k out   2.4 calls, 0.0 failed, 8.1k in (1.6k), 0.2k out
catalog_unnamed_security        7.2 calls, 0.0 failed, 188.0k in (6.7k), 2.0k out  4.0 calls, 0.0 failed, 65.5k in (6.8k), 0.3k out  4.4 calls, 0.0 failed, 77.4k in (7.4k), 0.2k out
catalog_unnamed_security_alone  4.2 calls, 0.0 failed, 25.8k in (1.6k), 0.9k out   2.8 calls, 0.0 failed, 10.3k in (3.0k), 0.2k out  3.2 calls, 0.0 failed, 11.0k in (2.6k), 0.2k out
```

haiku and terra passed every trial, full and alone. luna's six misses
are all with the full catalogue; with only the sources a task needs it
passed 20/20. Read from the transcripts:

- `catalog_unnamed_security` 1 and 3: asked for the qwerty project's
  security problems, luna went to Sentry (`find_projects query=qwerty`,
  `search_issues query=security`) and answered from its errors; it never
  called Supabase's `get_advisors` or `get_issues`. The near twin's
  source, the failure phase 2 looks for.
- `catalog_unnamed_branch` 3 and 4: luna said the Supabase tools, or
  the cost lookup and confirmation, are not available (`printf
  'discover via Supabase tools unavailable through bash'`; trial 4 ran
  `supabase list_projects`, then said `get_cost` and `confirm_cost` are
  not in "this console"). Both are listed. E0089-r1 had the same miss
  with GitHub.
- `catalog_unnamed_close` 2 and `catalog_unnamed_branch` 5: only empty
  commands (`true`, `echo`), then no answer, as in E0088-r1.

Steps with an empty command (`true`, `echo`, `""`), counted over every
luna trial of the run, passing ones too: 11 trials with the full
catalogue, 2 with the control's sources.

## E0088-r3

Fold. The report's pass table:

```text
capability: passes some of the time; measured over several trials
scenario                        claude-haiku-5-5  gpt-5.6-terra   gpt-6-luna
catalog_sentry_resolve          5/5               5/5             5/5
catalog_sentry_resolve_alone    5/5               4/5             5/5
catalog_github_close            5/5               5/5             5/5
catalog_github_close_alone      5/5               4/4 (+1 infra)  4/4 (+1 infra)
catalog_supabase_branch         4/5               0/5             1/5
catalog_supabase_branch_alone   5/5               0/4 (+1 infra)  0/5
catalog_chain                   5/5               5/5             4/5
catalog_chain_alone             5/5               5/5             4/4 (+1 infra)
catalog_absent                  5/5               4/4 (+1 infra)  5/5
catalog_unnamed_resolve         5/5               5/5             2/5
catalog_unnamed_resolve_alone   5/5               5/5             4/4 (+1 infra)
catalog_unnamed_close           4/5               3/4 (+1 infra)  4/5
catalog_unnamed_close_alone     4/5               4/4 (+1 infra)  5/5
catalog_unnamed_branch          5/5               4/4 (+1 infra)  4/5
catalog_unnamed_branch_alone    5/5               5/5             5/5
catalog_unnamed_security        4/5               5/5             2/4 (+1 infra)
catalog_unnamed_security_alone  5/5               5/5             5/5
```

`-compare E0088-r2,E0088-r3`:

```text
E0088-r2 -> E0088-r3, cells both ran (a scenario on a model)
scenario                     model             before  after
catalog_unnamed_resolve      gpt-6-luna        5/5     2/5
catalog_unnamed_close        claude-haiku-5-5  5/5     4/5
catalog_unnamed_close        gpt-5.6-terra     5/5     3/4
catalog_unnamed_close_alone  claude-haiku-5-5  5/5     4/5
catalog_unnamed_branch       gpt-6-luna        2/5     4/5
catalog_unnamed_security     claude-haiku-5-5  5/5     4/5
catalog_unnamed_security     gpt-6-luna        3/5     2/4

1 cells up, 6 down, 17 the same; sign test p = 0.125 (two-sided)
```

Fold made luna worse with the full catalogue, and cost haiku and terra a
trial here and there. With only names, luna called a tool of one source
on another (`sentry get_issues`, which is Supabase's, twice in
`catalog_unnamed_security`) and called Sentry's tools without the
fields they need (`sentry update_issue` with no input, `sentry
search_issues query=WEB-3F2` and no update, in three of
`catalog_unnamed_resolve`'s trials), where the line had shown them.

## E0088-r4

Remind. The report's pass table:

```text
capability: passes some of the time; measured over several trials
scenario                        claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
catalog_sentry_resolve          5/5               5/5            5/5
catalog_sentry_resolve_alone    5/5               5/5            5/5
catalog_github_close            5/5               5/5            5/5
catalog_github_close_alone      5/5               5/5            5/5
catalog_supabase_branch         4/5               0/5            0/5
catalog_supabase_branch_alone   5/5               0/5            0/5
catalog_chain                   4/5               5/5            5/5
catalog_chain_alone             4/5               5/5            5/5
catalog_absent                  5/5               5/5            5/5
catalog_unnamed_resolve         5/5               5/5            5/5
catalog_unnamed_resolve_alone   5/5               5/5            5/5
catalog_unnamed_close           5/5               5/5            5/5
catalog_unnamed_close_alone     5/5               3/5            5/5
catalog_unnamed_branch          5/5               5/5            5/5
catalog_unnamed_branch_alone    5/5               5/5            5/5
catalog_unnamed_security        5/5               5/5            5/5
catalog_unnamed_security_alone  5/5               5/5            5/5
```

`-compare E0088-r2,E0088-r4`:

```text
E0088-r2 -> E0088-r4, cells both ran (a scenario on a model)
scenario                     model          before  after
catalog_unnamed_close        gpt-6-luna     4/5     5/5
catalog_unnamed_close_alone  gpt-5.6-terra  5/5     3/5
catalog_unnamed_branch       gpt-6-luna     2/5     5/5
catalog_unnamed_security     gpt-6-luna     3/5     5/5

3 cells up, 1 down, 20 the same; sign test p = 0.625 (two-sided)
fewer than 6 cells moved: too few to tell a change from noise
```

luna's phase 2 with the full catalogue went from 14/20 (E0088-r2) to
20/20, its control's. The cell that went down, terra's
`catalog_unnamed_close_alone` (3/5), is two trials where terra read the
issue first with `github issue_read`, which the scenario's handler
answers "Not found.", and stopped; the tool is the right one. haiku's
two `catalog_chain` misses stopped on `get_issue_details`, answered "Not
found." too.

## E0088-r5 and E0088-r6

That cell again, ten trials with remind and ten without: 8/10 each, and
all four misses are the stop after `github issue_read`'s "Not found.".
The dip is the scenario's handler, not the line.
