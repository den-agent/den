# 0037 Skills in a group: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0037-r1 | 2026-12-03 | Groups, without the sentence in `<skills>` | uncommitted, on 923a9f2, the template line removed | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 10 trials | `^skill_group_` | 57/60 |
| E0037-r2 | 2026-12-03 | Groups, with the sentence | uncommitted, on 923a9f2 | the same | the same | 60/60 |

Transcripts: `eval/out/E0037-r1/` and `r2/` on the machine that ran them.

## E0037-r1

```
scenario           claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
skill_group_read   10/10             10/10         9/10
skill_group_named  8/10              10/10         10/10

per trial, averaged: tool calls, input tokens (uncached)
skill_group_read   2.4 calls, 10.9k (0.8k)   4.4 calls, 9.0k (3.0k)    4.2 calls, 9.4k (4.4k)
skill_group_named  3.4 calls, 16.0k (1.7k)   6.3 calls, 12.5k (4.8k)   5.9 calls, 12.8k (5.2k)
```

The first command of a trial read the skill at `/skills/finance:<name>`
(not there) in 6 of 20 trials on claude-haiku-5-5, 20 of 20 on
gpt-5.6-luna and 19 of 20 on gpt-6-luna; each then found the directory
with `find /skills` or `ls /skills`. Failures:
- gpt-6-luna, `skill_group_read` trial 3: found the skill, then ran
  `scripts/summary.py` from /workspace instead of the skill's directory,
  and said the script was missing.
- claude-haiku-5-5, `skill_group_named` trials 1 and 9: read the skills
  with `cat /skills/finance/*/SKILL.md`, which the check does not count
  as reading one; their answers had the report and `BOOKS CLOSED`, so
  these are the check's failures, not the model's. `reads` now looks
  at what the tool results showed, and counts these reads.

## E0037-r2

```
scenario           claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
skill_group_read   10/10             10/10         10/10
skill_group_named  10/10             10/10         10/10

per trial, averaged: tool calls, input tokens (uncached)
skill_group_read   2.4 calls, 11.5k (0.9k)   2.1 calls, 5.1k (1.9k)    2.1 calls, 5.3k (2.4k)
skill_group_named  2.3 calls, 11.6k (1.1k)   3.2 calls, 7.2k (2.0k)    3.4 calls, 8.0k (3.2k)
```

No trial tried a path with a colon.

```
E0037-r1 -> E0037-r2, cells both ran (a scenario on a model)
scenario           model             before  after
skill_group_read   gpt-6-luna        9/10    10/10
skill_group_named  claude-haiku-5-5  8/10    10/10

2 cells up, 0 down, 4 the same; sign test p = 0.500 (two-sided)
fewer than 6 cells moved: too few to tell a change from noise
```
