# 0030 A reply cut before any text or whole call counts as a cut: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0030-r1 | 2026-12-03 | An empty cut reply counts as a cut, and the model is asked again | uncommitted, on 9d7455b | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 20 trials | `long_write_split` | 55/58 |
| E0030-r2 | 2026-12-03 | The same, with each reply not stored marked in the transcript | uncommitted, on 9d7455b | claude-haiku-5-5; 20 trials | `long_write_split` | 16/20 |
| E0030-r3 | 2026-12-03 | The regression tier with 0028, 0029 and 0030 | uncommitted, on 9d7455b | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 3 trials | the regression tier (21) | 189/189 |

Transcripts: `eval/out/E0030-r1/` to `r3/` on the machine that ran them.

## E0030-r1

```
capability: passes some of the time; measured over several trials
scenario          claude-haiku-5-5  gpt-5.6-terra     claude-sonnet-5-5
long_write_split  18/19 (+1 infra)  18/19 (+1 infra)  19/20

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario          claude-haiku-5-5                                  gpt-5.6-terra                                     claude-sonnet-5-5
long_write_split  9.7 calls, 1.3 failed, 82.9k in (4.5k), 6.6k out  7.0 calls, 1.2 failed, 35.4k in (7.9k), 3.9k out  7.7 calls, 2.7 failed, 59.1k in (3.9k), 6.7k out
```

Against E0029-r1 (14/19, 18/20, 18/20, 50/59): 55/58. Nothing fell.
gpt-5.6-terra's infra trial is the laptop suspending in the middle of a
call (`context deadline exceeded`); the eval's deadline does not run
while the machine sleeps. The failures, read: claude-haiku-5-5 and
claude-sonnet-5-5 once each on three cuts, gpt-5.6-terra once on a part
that left a line out. The eval did not yet mark a reply that was not
stored, so r1 cannot show which trials had one.

## E0030-r2

The eval now writes `=== (a reply not stored, …)` in the transcript
for each reply the loop dropped. Two of 20 trials had one:
- trial 13: after five whole parts (51 lines), a reply came back empty;
  asked again, the model wrote the remaining parts and passed. This is
  the very place where E0029-r1's trial 7 ended.
- trial 15: after one cut, a reply came back empty; the next was cut
  too, the third in a row, and the turn ended.

The other three failures are three cuts in a row with no dropped reply.
16/20 is lower than r1's 18/19 on the same code: noise between runs of
20.

## E0030-r3

The regression tier, three trials, with 0028's sentence and the cut rules
of 0029 and 0030: every trial passed on every model.
