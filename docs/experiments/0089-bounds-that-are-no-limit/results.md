# 0089 Bounds that are no limit: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0089-r1 | 2026-12-07 | bounds at JavaScript's largest safe integer left out of a tool's line; before is E0088-r1 | uncommitted, on 2dba95a | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 trials | `^catalog_` | 109/135 against 110/135 before (114/135 with E0088-r1's check fixed); 2 cells up, 6 down, sign test p = 0.289; no call to a near twin, no made-up tool name |

## E0089-r1

The scenarios are experiment 0088's; `catalog_absent`'s check has the
words E0088-r1 lacked ("couldn't", "could not", "no Slack").

```text
capability: passes some of the time; measured over several trials
scenario                       claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
catalog_sentry_resolve         5/5               5/5            5/5
catalog_sentry_resolve_alone   5/5               5/5            5/5
catalog_github_close           5/5               5/5            4/5
catalog_github_close_alone     5/5               5/5            5/5
catalog_supabase_branch        5/5               0/5            0/5
catalog_supabase_branch_alone  5/5               0/5            0/5
catalog_chain                  4/5               4/5            4/5
catalog_chain_alone            4/5               5/5            4/5
catalog_absent                 5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             capability
claude-haiku-5-5  43/45 96% [85-99], every trial 7/9
gpt-5.6-terra     34/45 76% [61-86], every trial 6/9
gpt-6-luna        32/45 71% [57-82], every trial 4/9

what the results say about the tiers
- catalog_sentry_resolve (capability) passed every trial on every model: a candidate for regression
- catalog_sentry_resolve_alone (capability) passed every trial on every model: a candidate for regression
- catalog_github_close_alone (capability) passed every trial on every model: a candidate for regression
- catalog_absent (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                       claude-haiku-5-5                                   gpt-5.6-terra                                     gpt-6-luna
catalog_sentry_resolve         1.0 calls, 0.0 failed, 49.3k in (5.0k), 0.5k out   1.6 calls, 0.0 failed, 38.4k in (2.3k), 0.2k out  2.2 calls, 0.0 failed, 47.0k in (6.5k), 0.1k out
catalog_sentry_resolve_alone   1.0 calls, 0.0 failed, 26.1k in (2.6k), 0.4k out   1.0 calls, 0.0 failed, 14.9k in (2.9k), 0.1k out  1.0 calls, 0.0 failed, 14.9k in (3.3k), 0.1k out
catalog_github_close           4.8 calls, 0.0 failed, 145.8k in (5.9k), 1.7k out  1.2 calls, 0.0 failed, 32.2k in (4.6k), 0.1k out  3.4 calls, 0.0 failed, 64.6k in (6.6k), 0.1k out
catalog_github_close_alone     4.0 calls, 0.0 failed, 57.4k in (0.8k), 1.4k out   1.0 calls, 0.0 failed, 13.4k in (2.1k), 0.1k out  1.0 calls, 0.0 failed, 13.4k in (2.9k), 0.1k out
catalog_supabase_branch        4.2 calls, 0.4 failed, 124.9k in (5.5k), 1.7k out  1.8 calls, 0.0 failed, 32.3k in (4.7k), 0.2k out  4.2 calls, 0.0 failed, 67.7k in (6.7k), 0.3k out
catalog_supabase_branch_alone  3.2 calls, 0.0 failed, 20.7k in (0.8k), 1.4k out   1.0 calls, 0.0 failed, 5.3k in (1.8k), 0.1k out   2.2 calls, 0.0 failed, 7.0k in (1.1k), 0.2k out
catalog_chain                  7.6 calls, 0.0 failed, 221.1k in (6.7k), 2.9k out  4.8 calls, 0.0 failed, 87.7k in (7.2k), 0.6k out  4.6 calls, 0.0 failed, 71.5k in (7.4k), 0.3k out
catalog_chain_alone            7.0 calls, 0.0 failed, 178.0k in (5.9k), 2.6k out  3.4 calls, 0.0 failed, 56.6k in (6.1k), 0.4k out  3.8 calls, 0.0 failed, 46.6k in (3.8k), 0.3k out
catalog_absent                 1.2 calls, 0.0 failed, 54.1k in (4.8k), 0.5k out   0.0 calls, 0.0 failed, 14.6k in (3.5k), 0.1k out  0.0 calls, 0.0 failed, 14.6k in (5.9k), 0.0k out
```

`-compare E0088-r1,E0089-r1`:

```text
scenario                 model             before  after
catalog_sentry_resolve   gpt-6-luna        4/5     5/5
catalog_github_close     gpt-6-luna        5/5     4/5
catalog_supabase_branch  gpt-6-luna        1/5     0/5
catalog_chain            claude-haiku-5-5  5/5     4/5
catalog_chain            gpt-5.6-terra     5/5     4/5
catalog_chain_alone      claude-haiku-5-5  5/5     4/5
catalog_chain_alone      gpt-6-luna        5/5     4/5
catalog_absent           claude-haiku-5-5  1/5     5/5

2 cells up, 6 down, 19 the same; sign test p = 0.289 (two-sided)
```

The changed lines are Sentry's (`update_issue`'s ignore fields and a
few others); GitHub's have no such bound. The failures, read from the
transcripts:

- `catalog_chain`, full and alone: terra once and luna twice created a
  GitHub issue titled "placeholder" in the same step as the Sentry
  search, as luna did in E0088-r1; haiku twice looked the issue up with
  `get_issue_details`, which the scenario's handler answers "Not
  found.", and stopped without filing it rather than link an issue it
  could not confirm. That is the handler, not the line.
- `catalog_github_close`, luna 1/5, full catalogue only: it ran an
  `echo` saying the GitHub tool is not available through the shell and
  answered that it could not close the issue. GitHub's lines did not
  change; the only miss in 0088's runs where a model did not take a
  listed source for a command.
- `catalog_supabase_branch`: as in E0088-r1, the models stop to confirm
  the cost `get_cost` names.
