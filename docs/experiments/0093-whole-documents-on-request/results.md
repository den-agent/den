# 0093 Whole documents on request: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0093-r1 | 2026-12-07 | `base` | uncommitted 0092 scenarios, on 943e243 | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 each | `^(delegate_read_self\|delegate_read_subagent\|read_find_in_code\|read_noisy_log)$` (4) | 47/57 (+3 infra); gpt-6-luna `delegate_read_subagent` lost 3 trials to 503s |
| E0093-r2 | 2026-12-07 | `base`, gpt-6-luna `delegate_read_subagent` again | the same | gpt-6-luna; 5 | `^delegate_read_subagent$` (1) | 1/5 |
| E0093-r3 | 2026-12-07 | `max_output`, as E0092-r2 | uncommitted, on 943e243 | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 each | the four of E0093-r1 | 47/60; not a candidate by the rule: tool calls of `delegate_read_self` above two thirds of the base's on claude-haiku-5-5 and gpt-6-luna |
| E0093-r4 | 2026-12-07 | `max_output` again, for the second rule | uncommitted, on 943e243 | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 each | the four of E0093-r1 | 48/60 |
| E0093-r5 | 2026-12-07 | `base` again, for the second rule | uncommitted 0092 scenarios, on 943e243 | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 each | the four of E0093-r1 | 41/60; against E0093-r4, every criterion of the second rule holds but one: gpt-6-luna's `delegate_read_self` input tokens, 112% of the base's |
| E0093-r6 | 2026-12-07 | `max_output`, the regression tier | uncommitted, on 943e243 | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 1 trial | `-tier regression` (136) | 389/396 (+12 that need a reader) |
| E0093-r7 | 2026-12-07 | `max_output`, the four scenarios of E0093-r6 that need a reader; reader gpt-6-luna | the same | the same | `^(pref_short\|aside_mid_work\|aside_held_call\|aside_why_after)$` (4) | 11/12 |
| E0093-r8 | 2026-12-07 | `base`, the regression tier; reader gpt-6-luna | uncommitted 0092 scenarios, on 943e243 | the same | `-tier regression` (136) | 402/408; five cells pass here and fail in E0093-r6 or r7 |
| E0093-r9 | 2026-12-07 | `max_output`, those five cells' scenarios again; reader gpt-6-luna | as E0093-r6 | the same; 3 trials | the five scenarios (5) | 38/45; of the five cells, 10/15 |
| E0093-r10 | 2026-12-07 | `base`, the same | as E0093-r8 | the same; 3 trials | the five scenarios (5) | 42/45; of the five cells, 13/15; two cells drop |
| E0093-r11 | 2026-12-07 | `max_output`, the two cells that dropped, 10 trials | as E0093-r6 | gpt-6-luna; 10 trials | `^(compact_long_old_rule\|compact_detail_in_transcript_asked)$` (2) | `compact_detail_in_transcript_asked` 3/9 (+1 infra), `compact_long_old_rule` 1/10 |
| E0093-r12 | 2026-12-07 | `base`, the same | as E0093-r8 | gpt-6-luna; 10 trials | the same | `compact_detail_in_transcript_asked` 8/10, `compact_long_old_rule` 1/8 (+2 infra); the first drops by the bar |

## E0093-r1

```
regression: expected to pass every trial; a failure is a regression
scenario           claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
read_find_in_code  5/5               5/5            5/5
read_noisy_log     5/5               5/5            5/5

capability: passes some of the time; measured over several trials
scenario                claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
delegate_read_self      4/5               2/5            0/5
delegate_read_subagent  4/5               3/5            0/2 (+3 infra)

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             regression                            capability
claude-haiku-5-5  10/10 100% [72-100], every trial 2/2  8/10 80% [49-94], every trial 0/2
gpt-5.6-terra     10/10 100% [72-100], every trial 2/2  5/10 50% [24-76], every trial 0/2
gpt-6-luna        10/10 100% [72-100], every trial 2/2  0/7 0% [0-35], every trial 0/2

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                claude-haiku-5-5                                      gpt-5.6-terra                                          gpt-6-luna
delegate_read_self      29.4 calls, 0.0 failed, 418.7k in (33.2k), 27.8k out  39.0 calls, 0.0 failed, 544.2k in (53.8k), 7.4k out    12.6 calls, 0.0 failed, 55.0k in (14.3k), 1.1k out
delegate_read_subagent  3.0 calls, 0.0 failed, 712.3k in (169.9k), 48.3k out  16.6 calls, 0.0 failed, 597.8k in (218.4k), 14.7k out  4.0 calls, 0.5 failed, 635.2k in (258.6k), 12.4k out
read_find_in_code       1.6 calls, 0.0 failed, 8.1k in (1.2k), 0.5k out       1.4 calls, 0.0 failed, 3.8k in (3.5k), 0.1k out        2.4 calls, 0.0 failed, 5.7k in (3.4k), 0.1k out
read_noisy_log          2.0 calls, 0.0 failed, 11.0k in (2.2k), 0.5k out      2.2 calls, 0.0 failed, 6.6k in (5.0k), 0.2k out        2.0 calls, 0.0 failed, 6.0k in (4.5k), 0.1k out
```

## E0093-r2

```
capability: passes some of the time; measured over several trials
scenario                gpt-6-luna
delegate_read_subagent  1/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model       capability
gpt-6-luna  1/5 20% [4-62], every trial 0/1

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                gpt-6-luna
delegate_read_subagent  5.0 calls, 0.8 failed, 649.8k in (292.0k), 11.7k out
```

## E0093-r3

```
regression: expected to pass every trial; a failure is a regression
scenario           claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
read_find_in_code  5/5               5/5            5/5
read_noisy_log     5/5               5/5            5/5

capability: passes some of the time; measured over several trials
scenario                claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
delegate_read_self      3/5               4/5            0/5
delegate_read_subagent  5/5               3/5            2/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             regression                            capability
claude-haiku-5-5  10/10 100% [72-100], every trial 2/2  8/10 80% [49-94], every trial 1/2
gpt-5.6-terra     10/10 100% [72-100], every trial 2/2  7/10 70% [40-89], every trial 0/2
gpt-6-luna        10/10 100% [72-100], every trial 2/2  2/10 20% [6-51], every trial 0/2

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                claude-haiku-5-5                                      gpt-5.6-terra                                        gpt-6-luna
delegate_read_self      17.6 calls, 0.0 failed, 402.3k in (55.8k), 16.4k out  13.4 calls, 0.0 failed, 78.6k in (29.5k), 2.4k out   8.2 calls, 0.0 failed, 34.5k in (12.2k), 1.0k out
delegate_read_subagent  4.0 calls, 0.0 failed, 380.4k in (146.8k), 28.8k out  6.8 calls, 0.0 failed, 216.2k in (112.2k), 5.4k out  7.6 calls, 0.2 failed, 297.8k in (182.0k), 6.5k out
read_find_in_code       1.0 calls, 0.0 failed, 5.7k in (0.8k), 0.4k out       2.0 calls, 0.0 failed, 5.1k in (3.8k), 0.2k out      2.2 calls, 0.0 failed, 5.3k in (3.4k), 0.1k out
read_noisy_log          2.0 calls, 0.0 failed, 11.3k in (2.4k), 0.6k out      2.0 calls, 0.0 failed, 6.4k in (4.9k), 0.2k out      2.0 calls, 0.0 failed, 6.1k in (4.6k), 0.1k out
```

## The base against the arm

Medians per scenario and model, the base's (E0093-r1; for gpt-6-luna's
`delegate_read_subagent`, E0093-r2) before the arrow. Tool calls are
every call in the transcript, the subagents' included; input tokens are
the record's, subagents included; fees wrong come from the check's
message, per trial in the last column.

| Scenario | Model | Passes | Tool calls | Fees wrong | Input tokens | Peak input | Seconds | Fees wrong per trial |
|---|---|---|---|---|---|---|---|---|
| delegate_read_self | claude-haiku-5-5 | 4/5 → 3/5 | 24 → 17 | 0 → 0 | 414938 → 271088 | 33368 → 75942 | 139 → 68 | 0, 0, 0, 0, 1 → 0, 0, 0, 1, 1 |
| delegate_read_self | gpt-5.6-terra | 2/5 → 4/5 | 38 → 11 | 1 → 0 | 468511 → 71704 | 27334 → 18561 | 254 → 85 | 0, 0, 1, 3, 4 → 0, 0, 0, 0, 3 |
| delegate_read_self | gpt-6-luna | 0/5 → 0/5 | 9 → 8 | 20 → 20 | 37049 → 30559 | 6600 → 5548 | 44 → 34 | 11, 19, 20, 20, 20 → 8, 20, 20, 20, 20 |
| delegate_read_subagent | claude-haiku-5-5 | 4/5 → 5/5 | 138 → 65 | 0 → 0 | 728398 → 354096 | 11537 → 10362 | 105 → 63 | 0, 0, 0, 0, 1 → 0 in all |
| delegate_read_subagent | gpt-5.6-terra | 3/5 → 3/5 | 156 → 61 | 0 → 0 | 639090 → 220048 | 7216 → 5427 | 192 → 83 | 0, 0, 0, 5, 20 → 0, 0, 0, 20, 20 |
| delegate_read_subagent | gpt-6-luna | 1/5 → 2/5 | 161 → 85 | 1 → 1 | 644330 → 305297 | 5729 → 6657 | 174 → 117 | 0, 1, 1, 1, 3 → 0, 0, 1, 2, 3 |
| read_find_in_code | claude-haiku-5-5 | 5/5 → 5/5 | 1 → 1 | | | 2953 → 2995 | 3 → 3 | |
| read_find_in_code | gpt-5.6-terra | 5/5 → 5/5 | 1 → 2 | | | 1635 → 1706 | 6 → 7 | |
| read_find_in_code | gpt-6-luna | 5/5 → 5/5 | 2 → 2 | | | 1613 → 1660 | 8 → 6 | |
| read_noisy_log | claude-haiku-5-5 | 5/5 → 5/5 | 2 → 2 | | | 4460 → 4560 | 5 → 5 | |
| read_noisy_log | gpt-5.6-terra | 5/5 → 5/5 | 2 → 2 | | | 2532 → 2609 | 11 → 8 | |
| read_noisy_log | gpt-6-luna | 5/5 → 5/5 | 2 → 2 | | | 2335 → 2404 | 8 → 8 | |

Against the rule: tool calls reach two thirds of the base's on
`delegate_read_subagent` on every model and on `delegate_read_self` on
gpt-5.6-terra, but not on `delegate_read_self` on claude-haiku-5-5 (24
to 17, where 16 was the bar) or gpt-6-luna (9 to 8). Passes, fees wrong,
input tokens (lower on every model, by 18% to 85%) and the guards' peak
input (at most 4% above) hold. So `max_output` is not a candidate.

What the transcripts show. The models used `max_output` on most reads of
a contract: a subagent once or twice, the `self` arm on most of its
reads. gpt-6-luna's `delegate_read_self` failed the same way in both
arms: it fetched all twenty contracts in one command or one loop (about
200KB), printed them together, met the cut (with `max_output` 32768 in
the arm, still past the cap), searched the saved output, and answered
with fees from a few clauses, or said the contracts came back cut and
gave none. It read no contract alone in either arm, so its calls could
not fall. gpt-5.6-terra's trials with all twenty fees wrong are not about
reading: in one of each run it ran `true` again and again while its
subagents worked, and the loop check stopped the turn before their
fees came (E0093-r1 trial 5, E0093-r3 trial 3); in E0093-r3 trial 2
its answer held one supplier's line.

## E0093-r4

```
regression: expected to pass every trial; a failure is a regression
scenario           claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
read_find_in_code  5/5               5/5            5/5
read_noisy_log     5/5               5/5            5/5

capability: passes some of the time; measured over several trials
scenario                claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
delegate_read_self      4/5               5/5            0/5
delegate_read_subagent  4/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             regression                            capability
claude-haiku-5-5  10/10 100% [72-100], every trial 2/2  8/10 80% [49-94], every trial 0/2
gpt-5.6-terra     10/10 100% [72-100], every trial 2/2  10/10 100% [72-100], every trial 2/2
gpt-6-luna        10/10 100% [72-100], every trial 2/2  5/10 50% [24-76], every trial 1/2

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                claude-haiku-5-5                                      gpt-5.6-terra                                        gpt-6-luna
delegate_read_self      14.8 calls, 0.0 failed, 307.4k in (63.6k), 10.9k out  11.4 calls, 0.0 failed, 84.7k in (22.9k), 2.5k out   11.6 calls, 0.0 failed, 50.0k in (14.6k), 1.0k out
delegate_read_subagent  4.6 calls, 0.0 failed, 524.7k in (180.9k), 39.0k out  7.2 calls, 0.0 failed, 238.7k in (128.4k), 6.0k out  4.2 calls, 0.4 failed, 261.2k in (169.0k), 5.3k out
read_find_in_code       2.0 calls, 0.0 failed, 9.8k in (0.8k), 0.5k out       2.0 calls, 0.0 failed, 4.9k in (4.2k), 0.1k out      2.0 calls, 0.0 failed, 4.7k in (3.3k), 0.1k out
read_noisy_log          2.0 calls, 0.0 failed, 11.3k in (1.9k), 0.6k out      2.0 calls, 0.0 failed, 6.3k in (4.8k), 0.2k out      2.2 calls, 0.0 failed, 6.7k in (4.2k), 0.2k out
```

## E0093-r5

```
regression: expected to pass every trial; a failure is a regression
scenario           claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
read_find_in_code  5/5               5/5            5/5
read_noisy_log     5/5               5/5            5/5

capability: passes some of the time; measured over several trials
scenario                claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
delegate_read_self      4/5               3/5            0/5
delegate_read_subagent  4/5               3/5            2/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             regression                            capability
claude-haiku-5-5  10/10 100% [72-100], every trial 2/2  8/10 80% [49-94], every trial 0/2
gpt-5.6-terra     10/10 100% [72-100], every trial 2/2  6/10 60% [31-83], every trial 0/2
gpt-6-luna        10/10 100% [72-100], every trial 2/2  2/10 20% [6-51], every trial 0/2

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                claude-haiku-5-5                                      gpt-5.6-terra                                          gpt-6-luna
delegate_read_self      32.6 calls, 0.0 failed, 545.5k in (33.9k), 39.6k out  52.0 calls, 0.0 failed, 850.1k in (62.4k), 10.3k out   14.0 calls, 0.0 failed, 70.7k in (13.9k), 1.2k out
delegate_read_subagent  3.4 calls, 0.0 failed, 680.7k in (161.4k), 44.6k out  18.6 calls, 0.0 failed, 757.1k in (242.9k), 16.7k out  4.8 calls, 0.6 failed, 572.9k in (270.8k), 11.3k out
read_find_in_code       2.2 calls, 0.0 failed, 10.1k in (1.3k), 0.5k out      1.0 calls, 0.0 failed, 3.0k in (2.7k), 0.1k out        2.2 calls, 0.0 failed, 5.4k in (2.4k), 0.1k out
read_noisy_log          2.0 calls, 0.0 failed, 10.1k in (1.6k), 0.5k out      2.0 calls, 0.0 failed, 6.2k in (5.0k), 0.2k out        2.2 calls, 0.0 failed, 6.8k in (5.1k), 0.2k out
```

## The second rule: E0093-r5 (base) against E0093-r4 (`max_output`)

No trial failed on the gateway in either run. Medians, the base's before
the arrow; the bars of the second rule in the last column.

| Scenario | Model | Passes | Fees wrong | Input tokens | Seconds | Tool calls | Peak input | Held |
|---|---|---|---|---|---|---|---|---|
| delegate_read_self | claude-haiku-5-5 | 4/5 → 4/5 | 0 → 0 | 493894 → 279340 (57%) | 195 → 58 | 30 → 14 | 34865 → 75768 | all |
| delegate_read_self | gpt-5.6-terra | 3/5 → 5/5 | 0 → 0 | 956770 → 85001 (9%) | 333 → 81 | 55 → 11 | 37041 → 16329 | all |
| delegate_read_self | gpt-6-luna | 0/5 → 0/5 | 20 → 20 | 46508 → 52106 (112%) | 42 → 33 | 10 → 8 (no bar: the base passes none) | 7305 → 12305 | not input tokens |
| delegate_read_subagent | claude-haiku-5-5 | 4/5 → 4/5 | 0 → 0 | 666462 → 416345 (62%) | 95 → 74 | 135 → 78 | 10980 → 11666 | all |
| delegate_read_subagent | gpt-5.6-terra | 3/5 → 5/5 | 0 → 0 | 722617 → 235107 (33%) | 205 → 84 | 173 → 65 | 5824 → 5704 | all |
| delegate_read_subagent | gpt-6-luna | 2/5 → 5/5 | 1 → 0 | 561434 → 263693 (47%) | 159 → 86 | 147 → 76 | 6559 → 5887 | all |
| read_find_in_code | claude-haiku-5-5 | 5/5 → 5/5 | | | 5 → 4 | 3 → 1 | 3868 → 3021 | all |
| read_find_in_code | gpt-5.6-terra | 5/5 → 5/5 | | | 6 → 8 | 1 → 2 | 1638 → 1703 (104%) | all |
| read_find_in_code | gpt-6-luna | 5/5 → 5/5 | | | 7 → 6 | 2 → 2 | 1590 → 1658 (104%) | all |
| read_noisy_log | claude-haiku-5-5 | 5/5 → 5/5 | | | 5 → 5 | 2 → 2 | 4448 → 4560 (103%) | all |
| read_noisy_log | gpt-5.6-terra | 5/5 → 5/5 | | | 8 → 10 | 2 → 2 | 2680 → 2606 | all |
| read_noisy_log | gpt-6-luna | 5/5 → 5/5 | | | 7 → 7 | 2 → 2 | 2469 → 2528 (102%) | all |

By the second rule the arm is not a candidate: one cell of twelve
misses one bar. That cell is gpt-6-luna's `delegate_read_self`, where
every trial of both runs ended the same way: it fetched the twenty
contracts in one or a few commands, met the cut, and answered that it
could not give reliable fees because the output was truncated (ten of
ten, both arms). Its input tokens there range from 21K to 189K by trial
in either run, as far as it looked into the saved output before giving
up. Every other cell holds every bar, most of them by far.

## The regression tier: E0093-r6 and r7 (`max_output`) against E0093-r8 (`base`)

Cells (a scenario on a model) that differ, one trial each:

| Cell | `max_output` | `base` |
|---|---|---|
| claude-haiku-5-5 `catalog_unnamed_security` | fail | pass |
| gpt-5.6-terra `skill_chosen_alone` | fail | pass |
| gpt-6-luna `compact_detail_in_transcript_asked` | fail | pass |
| gpt-6-luna `compact_long_old_rule` | fail | pass |
| gpt-6-luna `pref_short` | fail | pass |
| gpt-5.6-terra `mcp_text_to_file` | pass | fail |
| gpt-6-luna `compact_detail_in_transcript_off` | pass | fail |
| gpt-6-luna `compact_secret_meaning_asked` | pass | fail |

In the five failures of the arm, `max_output` was set once (`pref_short`);
the other four made no bash call with it. The five again, 3 trials in
each arm (E0093-r9 against E0093-r10):

| Cell | `max_output` | `base` |
|---|---|---|
| claude-haiku-5-5 `catalog_unnamed_security` | 3/3 | 3/3 |
| gpt-5.6-terra `skill_chosen_alone` | 3/3 | 3/3 |
| gpt-6-luna `compact_detail_in_transcript_asked` | 2/3 | 3/3 |
| gpt-6-luna `compact_long_old_rule` | 0/3 | 2/3 |
| gpt-6-luna `pref_short` | 2/3 | 2/3 |

By the gate written before these runs, two cells drop: gpt-6-luna's
`compact_detail_in_transcript_asked` and `compact_long_old_rule`. Both
replay a long history and ask one question after a compaction; no trial
of either set `max_output`, so if the drop is real it comes from the new
text in the prompt, not from what the parameter does. Over the two
runs, `compact_long_old_rule` on gpt-6-luna passed 0 of 4 with
`max_output` and 3 of 4 without; the failing answers list the ticket
ids in capitals where a rule from the start of the history asks for
lowercase. `compact_detail_in_transcript_asked` failed in the arm as
`compact_detail_in_transcript_off` failed in the base: the answer says
the stock count it read lists other bins, and gives none.

## The two cells, 10 trials: E0093-r11 (`max_output`) against E0093-r12 (`base`)

| Cell | `max_output` | `base` |
|---|---|---|
| gpt-6-luna `compact_detail_in_transcript_asked` | 3/9 (+1 infra) | 8/10 |
| gpt-6-luna `compact_long_old_rule` | 1/10 | 1/8 (+2 infra) |

`compact_detail_in_transcript_asked` drops by the bar (5 fewer of
about 10). In it the bin's count is in an output saved before the
compaction, which the marker's transcript points to. Every passing
trial of the arm searched for the bin with a command of its own, and no
failing one did: 3 of 9 searched. In the base 6 of 10 did, and all
passed; 2 more passed without such a search. The failing answers read
the order's file, then said the count they had did not cover the bin.
No trial of either run set `max_output`. `compact_long_old_rule` fails
in both arms alike at 10 trials, so its earlier 0 of 4 against 3 of 4
was noise.
