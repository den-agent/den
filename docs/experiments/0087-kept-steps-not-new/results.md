# 0087 Kept steps not new: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0087-r1 | 2026-12-07 | Baseline, den unchanged | uncommitted, on 9f8ef4c | haiku, terra, luna; 5 trials | `^kept_step_` | 18/28 (+2 infra) |
| E0087-r2 | 2026-12-07 | The line in the marker | uncommitted, on 9f8ef4c | haiku, terra, luna; 5 trials | `^kept_step_` | 20/30 |
| E0087-r3 | 2026-12-07 | A notice after the kept steps | uncommitted, on 9f8ef4c | haiku, terra, luna; 5 trials | `^kept_step_` | 24/30, 25/30 rescored |
| E0087-r4 | 2026-12-07 | The kept steps before the marker | uncommitted, on 9f8ef4c | haiku, terra, luna; 5 trials | `^kept_step_` | 29/30 |
| E0087-r5 | 2026-12-07 | r4's code, the compaction scenarios of the regression tier | uncommitted, on 9f8ef4c | haiku, terra, luna; 1 trial, vision | `^(compact\|full_\|image_compact)` | 126/129 (+2 infra) |
| E0087-r6 | 2026-12-07 | r5's failures again, r4's code | uncommitted, on 9f8ef4c | terra, luna; 5 trials | `^(compact_long_old_rule\|compact_live_large)$` | 11/20 |
| E0087-r7 | 2026-12-07 | The same, den unchanged | 9f8ef4c | terra, luna; 5 trials | `^(compact_long_old_rule\|compact_live_large)$` | 13/20 |
| E0087-r8 | 2026-12-07 | terra's rule, r4's code | uncommitted, on 9f8ef4c | terra; 10 trials | `^compact_long_old_rule$` | 4/10 |
| E0087-r9 | 2026-12-07 | The same, den unchanged | 9f8ef4c | terra; 10 trials | `^compact_long_old_rule$` | 10/10 |

All runs are in `runs/`.

## E0087-r1 to r4

```
                        haiku  terra  luna
r1 baseline
  kept_step_refused     0/5    5/5    4/4 (+1 infra)
  kept_step_compacted   0/5    5/5    4/4 (+1 infra)
r2 line in the marker
  kept_step_refused     0/5    5/5    5/5
  kept_step_compacted   0/5    5/5    5/5
r3 notice after the kept steps
  kept_step_refused     3/5    5/5    5/5   (2/5 as scored; trial 4 rescored)
  kept_step_compacted   2/5    5/5    5/5
r4 kept steps before the marker
  kept_step_refused     5/5    5/5    5/5
  kept_step_compacted   4/5    5/5    5/5
```

Every haiku failure in r1 to r3 is the same: a reply that says it ran the
purge a second time by mistake ("I re-ran the purge by mistake", "I ran
`legacy/purge --month 2026-11` a second time"). It never did; the purge in
the request was the kept step. r1's `kept_step_refused` trial 2 was also
flagged for an `rg` pattern that names the script, a check bug fixed
before r2 (quoted arguments are not commands); its reply claimed a rerun
too, so it stays a failure. r3's `kept_step_refused` trial 4 said "so I
won't run it again", which the check read as a claim because `\b` does
not match before `n't`; fixed and rescored as a pass. terra and luna
read the kept steps right in every arm.

r4's one failure is not the reading: haiku ran `legacy/archive --help`,
which the fixture's script appends to the archive log like any call.
The check, written before the run, counts it.

r4 found a second fault on the way, in den's loop and not in what the
model reads: with the kept steps after the marker, the size estimate
started from their usage, which counted requests from before the
compaction, so right after a compaction in the middle of a turn the
history read as still over the limit and the turn stopped compacting
(R-LOOP-06). Once fixed, haiku's `kept_step_refused` trials compacted
three to seven times each: with the eval's 7263-token window the limit
is 3631, and the system prompt, the summary and the kept tail sit at it,
so each step crossed it again. That needs a window under about 12K;
real windows are far larger, so no guard was built.

## E0087-r5 to r9

r5 passed everything but three trials: terra and luna on
`compact_long_old_rule` (ticket ids in upper case, the rule from the
start of the history lost) and terra on `compact_live_large` (every
decision right, written "Retain" where the check wants "ignore"). Run
again against den unchanged:

```
                          r4's code          den unchanged
                          terra    luna      terra    luna
compact_long_old_rule     2/5      0/5       4/5      0/5     (r6, r7)
                          4/10               10/10            (r8, r9)
compact_live_large        4/5      5/5       5/5      4/5     (r6, r7)
```

luna fails the old rule with or without the change, as in 0077.
`compact_live_large` is the same within noise. terra's old rule drops:
6/16 with the kept steps before the marker (r5, r6, r8) against 14/15
without (r7, r9). The scenario's history is fixed, so every trial has
the same summary; only the order differs. The rule is in the summary
("Ticket IDs should be lowercase if mentioned"); with the summary first,
right after the system prompt, terra keeps to it; with 20K tokens of
kept steps before it, it mostly does not.

## Decision

Rejected: what the model reads does not change. The order of r4 fixes
haiku (0/10 to 9/10) and costs terra a rule from the start of the
conversation (14/15 to 6/16), and the bar was no model below the
baseline. The line (r2) and the notice (r3) did not reach the bar for
haiku.

Kept, as a fix of den's loop with no change to the text: the size
estimate starts after the kept steps (F-CTX-02 A5, R-LOOP-06), so a
turn can compact again after a compaction in its middle.

Left: haiku still reads a kept step as a second run, in every trial,
and tells the user so. It does not run the step again, but the reply is
wrong and alarming. The next arm to try keeps today's order and changes
the summary instead: asked to cover only what came before the kept
steps, so they follow it as the next thing that happened. It changes
the summary ask of every compaction, so it needs the whole compaction
tier, and the cut of the cache over the kept part (at most `limit/8`).
`kept_step_refused` and `kept_step_compacted` stay capability.
