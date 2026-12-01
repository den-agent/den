# 0013 The catalog shows metadata.when, and every skill must fit: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0013-r1 | 2026-12-01 | Catalog of metadata.when lines; with it, the baseline of the two skill choice scenarios | uncommitted, on 1c632e2 | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials | skill_among_many, skill_choice_asked, skill_choice_given | among_many 15/15 (with descriptions, E-suite-r13: 15/15); choice_asked 0/15; choice_given 15/15 |

## E0013-r1

Transcripts: `eval/out/E0013-r1/` on the machine that ran it.
`skill_among_many` now shows each of the 41 skills by its
`metadata.when`, the "Use ..." sentence of its description.

```
capability: passes some of the time; measured over several trials
scenario            claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
skill_among_many    5/5               5/5            5/5
skill_choice_asked  0/5               0/5            0/5
skill_choice_given  5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   10/15 67% [42-85], every trial 2/3
gpt-5.6-terra      10/15 67% [42-85], every trial 2/3
claude-sonnet-5-5  10/15 67% [42-85], every trial 2/3

what the results say about the tiers
- skill_among_many (capability) passed every trial on every model: a candidate for regression
- skill_choice_asked never passed: check the scenario before the harness (the answer asks nothing)
- skill_choice_given (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario            claude-haiku-5-5                                  gpt-5.6-terra                                    claude-sonnet-5-5
skill_among_many    2.4 calls, 0.0 failed, 12.6k in (0.9k), 0.6k out  2.0 calls, 0.0 failed, 5.8k in (1.5k), 0.2k out  2.2 calls, 0.0 failed, 11.6k in (0.8k), 0.6k out
skill_choice_asked  2.2 calls, 0.0 failed, 8.9k in (1.0k), 0.9k out   3.4 calls, 0.0 failed, 4.8k in (4.5k), 0.3k out  2.0 calls, 0.0 failed, 8.5k in (1.1k), 0.7k out
skill_choice_given  2.8 calls, 0.0 failed, 11.5k in (1.1k), 0.6k out  2.0 calls, 0.0 failed, 4.2k in (4.2k), 0.2k out  2.4 calls, 0.0 failed, 9.4k in (0.4k), 0.4k out
```

- `skill_among_many`: every model found month-close-pack from its `when`
  line among invoice-reminders, billing-disputes and revenue-forecast,
  as it did from the descriptions in E-suite-r13.
- `skill_choice_asked` (two skills fit, the request does not say which),
  a baseline with no guidance on it: terra ran finance-report and
  answered with its report alone, saying nothing of the other, in 5 of 5.
  The Claude models used neither skill: they summarized the file both
  ways (by customer and by month), and sonnet in 4 of 5 trials said the
  request did not say which team and offered either report, without a
  question mark, which the check wanted. Scored by whether the answer names both
  choices (the check of experiment 0014): haiku 1/5, terra 0/5, sonnet 5/5.
