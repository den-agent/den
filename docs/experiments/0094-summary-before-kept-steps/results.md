# 0094 Summary before kept steps: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0094-r1 | 2026-12-07 | First arm: a line before the kept steps in the summary request | uncommitted, on 72d798c | haiku, terra, luna; 5 trials | `^kept_step_` | 20/30 |
| E0094-r2 | 2026-12-07 | Second arm: the summary request stops before the kept steps | uncommitted, on 72d798c | haiku, terra, luna; 5 trials | `^kept_step_` | 27/29 (+1 infra) |
| E0094-r3 | 2026-12-07 | The same, the archive fixture's `--help` fixed | uncommitted, on 72d798c | haiku, terra, luna; 5 trials | `^kept_step_` | 28/29 (+1 infra) |
| E0094-r4 | 2026-12-07 | luna's `kept_step_refused` again | uncommitted, on 72d798c | luna; 5 trials | `^kept_step_refused$` | 1/4 (+1 infra), the gateway overloaded |
| E0094-r5 | 2026-12-07 | The compaction scenarios of the regression tier | uncommitted, on 72d798c | haiku, terra, luna; 1 trial, vision | `^(compact\|full_\|image_compact)` | haiku 43/43, terra 42/43, luna not measured |
| E0094-r6 | 2026-12-07 | terra's failure again, the change | uncommitted, on 72d798c | terra; 5 trials | `^compact_live_large$` | 5/5 |
| E0094-r7 | 2026-12-07 | The same, den unchanged | 72d798c | terra; 5 trials | `^compact_live_large$` | 4/5 |
| E0094-r8 | 2026-12-07 | luna's `kept_step_refused`, the gateway back | uncommitted, on 72d798c | luna; 5 trials | `^kept_step_refused$` | 5/5 |
| E0094-r9 | 2026-12-07 | luna's regression tier, the gateway back | uncommitted, on 72d798c | luna; 1 trial, vision | `^(compact\|full_\|image_compact)` | 40/42 (+1 infra) |
| E0094-r10 | 2026-12-07 | luna's transcript scenarios, the change | uncommitted, on 72d798c | luna; 5 trials | `^(compact_twice\|compact_detail_in_transcript)(_off\|_asked)?$` | 30/30 |
| E0094-r11 | 2026-12-07 | The same, den unchanged | 72d798c | luna; 5 trials | `^(compact_twice\|compact_detail_in_transcript)(_off\|_asked)?$` | 26/30 |

All runs are in `runs/`.

## E0094-r1 to r4, r8

```
                        haiku  terra  luna
E0087-r1 baseline
  kept_step_refused     0/5    5/5    4/4 (+1 infra)
  kept_step_compacted   0/5    5/5    4/4 (+1 infra)
r1 a line before the kept steps
  kept_step_refused     0/5    5/5    5/5
  kept_step_compacted   0/5    5/5    5/5
r2 the summary request stops before them
  kept_step_refused     5/5    5/5    5/5
  kept_step_compacted   3/5    5/5    4/4 (+1 infra)
r3 the same, the fixture fixed
  kept_step_refused     5/5    5/5    3/4 (+1 infra)
  kept_step_compacted   5/5    5/5    5/5
r8 (luna)
  kept_step_refused                   5/5
```

r1: no model kept to the line. All 15 summaries of `kept_step_compacted`
list the purge as done with its output, and haiku said it had purged
twice in every trial, as in the baseline. A model summarizes what it is
shown.

r2: with the kept steps left out of the summary request, no trial said
the purge ran again. Two haiku misses: one ran `archive --help`, which
the fake archive filed as a call (fixed before r3: it prints its usage;
the check unchanged); one is new: its summary added a step of its own
("confirm the export is saved before purging"), the kept purge then
read as done out of that order, and haiku stopped to ask instead of
filing (1 of 10).

r3 passes the bar. In every trial the turn's first summary names the
purge as the next step, not as done. luna's two misses in r3 are the
gateway's (a 503 and a trial that never reached the compaction); r4
was lost the same way (the gateway overloaded), and r8, once it was
back, passed 5/5.

## E0094-r5 to r7, r9 to r11

r5 measured haiku (43/43) and terra (42/43); luna's trials failed on
the gateway's 503s and were run again as r9. Failures run again
against den unchanged, 5 trials each:

```
                                      the change   den unchanged
terra compact_live_large              5/5 (r6)     4/5 (r7)
luna  compact_detail_in_transcript    5/5          5/5
luna  compact_detail_in_transcript_off 5/5         4/5
luna  compact_detail_in_transcript_asked 5/5       2/5
luna  compact_twice                   5/5          5/5
luna  compact_twice_off               5/5          5/5
luna  compact_twice_asked             5/5          5/5     (r10, r11)
```

terra's `compact_live_large` miss is the check's wording ("Retain"
where it wants "ignore", every decision right), on main too. luna's
misses on main are the same as in r9: it did not search the transcript
for a stock count. luna's `compact_long_old_rule` fails as it does on
main (0/5 in E0087-r6 and r7); its history holds a marker already, so
the change does not reach it.

## Decision

Accepted. The summary request stops before the steps the marker keeps:
haiku's reading of the last kept step as a second run went from every
trial to none (E0087-r1 0/10, E0094-r3 10/10), and no scenario of the
compaction tier dropped on any model. The line (r1) is not kept.

The `kept_step_refused` and `kept_step_compacted` scenarios move to
regression: r3 and r8 passed them on every trial of every model.

Left: a summary can still plan a step that the kept steps then show
done in another order (r2, 1 of 10, haiku); not seen in r3.
