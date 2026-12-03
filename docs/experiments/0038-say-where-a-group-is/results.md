# 0038 Say where a grouped skill is: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0038-r1 | 2026-12-03 | Before: groups, without the sentence | uncommitted, on 923a9f2, the template line removed | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 10 trials | `^skill_group_` | 57/60, misses 3, 20, 17 of 20 |
| E0038-r2 | 2026-12-03 | After: with the sentence | uncommitted, on 923a9f2 | the same | the same | 60/60, misses 0, 0, 1 of 20 |

A miss is a trial with a command that reads a path starting with
`/skills/finance:`, counted in the transcripts. Transcripts:
`eval/out/E0038-r1/` and `r2/` on the machine that ran them.

## E0038-r1

```
scenario           claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
skill_group_read   10/10             10/10         10/10
skill_group_named  7/10              10/10         10/10

per trial, averaged: tool calls, input tokens (uncached)
skill_group_read   2.6 calls, 11.7k (0.7k)  4.0 calls, 9.1k (3.0k)   4.5 calls, 10.1k (5.1k)
skill_group_named  3.2 calls, 13.8k (1.2k)  5.5 calls, 12.0k (5.0k)  5.2 calls, 11.5k (5.7k)
```

Misses: 3 of 20 trials on claude-haiku-5-5, 20 on gpt-5.6-luna, 17 on
gpt-6-luna. The three failures, claude-haiku-5-5 `skill_group_named`
trials 1, 2 and 6, read the skills with `find -exec cat` or a loop
over `/skills/finance/*/`, which the check does not count as reading
one; their answers had the report and `BOOKS CLOSED`. They are the
check's failures, not the model's. `reads` now looks at what the tool
results showed, and counts these reads.

## E0038-r2

```
scenario           claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
skill_group_read   10/10             10/10         10/10
skill_group_named  10/10             10/10         10/10

per trial, averaged: tool calls, input tokens (uncached)
skill_group_read   2.5 calls, 11.9k (0.9k)  2.2 calls, 5.4k (2.1k)  2.2 calls, 5.5k (2.9k)
skill_group_named  2.8 calls, 13.6k (1.3k)  3.0 calls, 7.2k (2.3k)  3.3 calls, 7.8k (4.2k)
```

Misses: 0, 0 and 1 (gpt-6-luna, `skill_group_read` trial 2, which then
read the right path).

```
E0038-r1 -> E0038-r2, cells both ran (a scenario on a model)
scenario           model             before  after
skill_group_named  claude-haiku-5-5  7/10    10/10

1 cells up, 0 down, 5 the same; sign test p = 1.000 (two-sided)
```
