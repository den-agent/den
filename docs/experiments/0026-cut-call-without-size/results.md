# 0026 A cut call's result says the limit, not the call's size: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0026-r1 | 2026-12-03 | The cut call's result without "after N of input" | uncommitted, on 9d7455b | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 20 trials | `long_write_split` | 40/59, one trial lost to the gateway |
| E0026-r2 | 2026-12-03 | The regression tier with it | uncommitted, on 9d7455b | the same; 3 trials | the regression tier (21) | 189/189 |

Transcripts: `eval/out/E0026-r1/` and `r2/` on the machine that ran them.

## E0026-r1

```
capability: passes some of the time; measured over several trials
scenario          claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
long_write_split  9/19 (+1 infra)   18/20          13/20
```

Against the old words, the 20 trials of E0024-r1 to r3 and E0025-r3:

| | claude-haiku-5-5 | gpt-5.6-terra | claude-sonnet-5-5 |
|---|---|---|---|
| before | 7/20 | 13/20 | 14/20 |
| after | 9/19 | 18/20 | 13/20 |

Most failures, before and after, are a second cut call right after the
first: the model splits, and its first part is still over the limit, so
the turn stops (0011). In a few, a part was written and the turn stopped
before the rest. One trial ended on a gateway error.

## E0026-r2

```
per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              regression
claude-haiku-5-5   63/63 100% [94-100], every trial 21/21
gpt-5.6-terra      63/63 100% [94-100], every trial 21/21
claude-sonnet-5-5  63/63 100% [94-100], every trial 21/21
```
