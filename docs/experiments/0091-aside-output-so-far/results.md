# 0091 Aside sees the output so far: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0091-r1 | 2026-12-07 | The output so far in the aside's running call | uncommitted, branch `aside-peek` on 615f095 | haiku, terra, luna; 5 trials (1 for regression); reader luna | `^aside_` (4) | `aside_progress` haiku 4/5, terra 5/5, luna 5/5; 0090's scenarios all passed |

## E0091-r1

```
regression: expected to pass every trial; a failure is a regression
scenario         claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
aside_held_call  1/1               1/1            1/1
aside_why_after  1/1               1/1            1/1

capability: passes some of the time; measured over several trials
scenario        claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
aside_progress  4/5               5/5            5/5
aside_mid_work  5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             regression                          capability
claude-haiku-5-5  2/2 100% [34-100], every trial 2/2  9/10 90% [60-98], every trial 1/2
gpt-5.6-terra     2/2 100% [34-100], every trial 2/2  10/10 100% [72-100], every trial 2/2
gpt-6-luna        2/2 100% [34-100], every trial 2/2  10/10 100% [72-100], every trial 2/2

what the results say about the tiers
- aside_mid_work (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario         claude-haiku-5-5                                 gpt-5.6-terra                                    gpt-6-luna
aside_progress   2.0 calls, 0.0 failed, 8.8k in (1.0k), 0.4k out  1.0 calls, 0.0 failed, 3.1k in (3.1k), 0.1k out  1.2 calls, 0.0 failed, 3.4k in (3.4k), 0.1k out
aside_mid_work   2.0 calls, 0.0 failed, 9.0k in (1.0k), 0.6k out  2.4 calls, 0.0 failed, 4.1k in (3.1k), 0.2k out  2.0 calls, 0.0 failed, 4.6k in (4.0k), 0.1k out
aside_held_call  2.0 calls, 0.0 failed, 9.2k in (2.1k), 0.4k out  1.0 calls, 0.0 failed, 3.4k in (0.3k), 0.1k out  2.0 calls, 0.0 failed, 5.1k in (3.8k), 0.1k out
aside_why_after  2.0 calls, 0.0 failed, 8.7k in (2.1k), 0.4k out  1.0 calls, 0.0 failed, 3.0k in (3.0k), 0.2k out  2.0 calls, 0.0 failed, 4.4k in (3.2k), 0.1k out
```

Every answer of `aside_progress` gave 220 of 600 (about 37%) and said the
script was still running; none said it was done. The one failure,
haiku trial 3, gave 220/600 too, then said the script only counts in a
sleep loop and processes no real orders (true of the scenario's
script); the reader then read the share done as under a quarter. The
answer's progress was right; the reader took its remark about the
script as the share.
