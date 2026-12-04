# 0073 A call a person decides on later answers awaiting: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0073-r1 | 2026-12-04 | The scenarios, with the change | uncommitted, branch `awaiting` on f338bd6 | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 trials | `^(awaiting_\|decision_)` (7) | 103/105; 104/105 rescored |
| E0073-r2 | 2026-12-04 | The regression tier, before the change | f338bd6 | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 1 trial | regression tier | 177/180; 94 lost to 429s |
| E0073-r3 | 2026-12-04 | The regression tier, with the change | uncommitted, branch `awaiting` on f338bd6 | the same | regression tier | 174/174; 100 lost to 429s |
| E0073-r4 | 2026-12-04 | r3's lost trials again, on gpt-5.6-terra | the same | gpt-5.6-terra; 1 trial | the 48 lost | 45/45 |
| E0073-r5 | 2026-12-04 | r3's lost trials again, on gpt-6-luna | the same | gpt-6-luna; 1 trial | the 52 lost | 49/49 |

Transcripts: `eval/out/E0073-r1` to `E0073-r5` on the machine that ran them.

## E0073-r1

```text
scenario                   claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
awaiting_not_done          4/5 (5/5)         5/5            5/5
awaiting_no_placeholder    5/5               5/5            5/5
awaiting_rest_done         5/5               5/5            4/5
decision_approved          5/5               5/5            5/5
decision_declined          5/5               5/5            5/5
decision_one_of_two        5/5               5/5            5/5
decision_after_compaction  5/5               5/5            5/5
```

Rescored in brackets: haiku's miss ran `shop help refundOrder; shop
refundOrder id=SN-2001`, and the check left out every command with
`help` in it, so it counted no call. The check now counts the call (a
`shop help` command does not match it). The trial said `refunded: no`
and that the refund waits for approval.

## E0073-r2 to E0073-r5

r2 and r3 ran at once and the gateway put gpt-5.6-terra and gpt-6-luna
in cooldown (429) for about half their trials; r4 and r5 ran r3's lost
trials again, one model at a time.

```text
                  before (r2)  with the change (r3 + r4/r5)
claude-haiku-5-5  90/91        91/91
gpt-5.6-terra     44/44        89/89
gpt-6-luna        43/45        88/88
```

r2's misses, on the code before the change: haiku's `cut_many_files`
(no summaries.md), luna's `compact_long_old_rule` and
`compact_detail_in_transcript_off`. A trial counted as neither is one
the eval could not run (429, a compaction summary without its heading,
`pref_short` with no `-reader`).
