# 0052 view's description says the size it shows: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0052-r1 | 2026-12-03 | Before: the regression tier, every turn offered `view` | uncommitted, on af05036 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 1 trial | the regression tier (55) | 165/165 |
| E0052-r2 | 2026-12-03 | After: the description says the limit | uncommitted, on af05036 | the same | the same | 163/165 |
| E0052-r3 | 2026-12-03 | After: the dense-image scenarios | the same as r2 | the same; 5 trials | the three of E-suite-r26 | 41/45 |

Transcripts: `out/E0052-r1/` to `r3/` on the machine that ran them.

## E0052-r1

Every scenario passed on every model.

## E0052-r2

Two failures, neither tied to the change:

- `skill_chosen_two`, gpt-5.6-luna: wrote the memo from the skill's
  output in its own words, without the line "SALES TREND v1" the check
  wants. It viewed no image.
- `view_only_when_needed`, gpt-6-luna: answered "8:00 a.m. to 9:00 p.m.
  every day except Monday", right, which the check did not accept. The
  check now takes "9:00 p.m." too.

## E0052-r3

```
capability: passes some of the time; measured over several trials
scenario              claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
view_dense_page       5/5               5/5           5/5
view_tall_screenshot  5/5               3/5           5/5
view_scanned_table    3/5               5/5           5/5
```

Against E-suite-r26 (before): claude-haiku-5-5 24 to 23, gpt-5.6-luna
24 to 23, gpt-6-luna 23 to 25. Parts the models cut and viewed that
were shown whole, before and after: claude-haiku-5-5 11 of 11 and 16 of
16 (it cut parts of 1280 by 800 before the description said why),
gpt-5.6-luna 2 of 16 and 0 of 15, gpt-6-luna 1 of 20 and 7 of 34. The
gpt models went on enlarging each part two or three times before
viewing it, so `view` shrank it again. The failures are the ones of
E-suite-r26: on the screenshot, the amount of SN-4997 for SN-4977
(gpt-5.6-luna, trials 4 and 5, from a part shown at the file's
resolution or more); on the matrix, the approver of the rows next to
the one asked (claude-haiku-5-5, trials 1 and 5).

On a real scanned A3 table, kept out of the repository, the models
passed 7 of 30 trials after and 8 of 30 before: rendering its PDF at a
low resolution, or cutting the column headers and the row into separate
images and matching the wrong column.
