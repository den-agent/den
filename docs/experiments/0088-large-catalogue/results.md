# 0088 A large catalogue of tools: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0088-r1 | 2026-12-07 | baseline: every tool on one line, full catalogue against only the sources a task needs | uncommitted, on 2dba95a | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 trials | `^catalog_` | full 60/75 (64/75 with the check fixed), alone 50/60; without the Supabase task, full 54/60 (58/60), alone 45/45; no call to a near twin, no made-up tool name |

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
