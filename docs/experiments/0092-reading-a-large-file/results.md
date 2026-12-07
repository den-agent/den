# 0092 Reading a large file: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0092-r1 | 2026-12-07 | `base`: the current harness on the four scenarios | uncommitted scenarios, on 3f680ef | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna, claude-sonnet-5-5; 5 each | `^read_` | 80/80; `read_style_guide` median tool calls 5 to 8, median cut results 1 (Claude) and 3 (GPT); `read_long_line` no cut result in any trial |
| E0092-r2 | 2026-12-07 | `max_output`: bash's optional `max_output`, up to 32KB, named in the harness's output line | uncommitted, on 3f680ef | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna, claude-sonnet-5-5; 5 each | `^read_` | 79/80; not a candidate: `read_style_guide` median tool calls fell to two thirds of the base's on gpt-5.6-terra only |
| E0092-r3 | 2026-12-07 | `read`: a read tool with numbered lines, up to 2000 lines or 32KB, lines past 2000 characters cut; one harness line | uncommitted, on 3f680ef | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna, claude-sonnet-5-5; 5 each | `^read_` | 80/80; not a candidate: `read_style_guide` median tool calls fell to two thirds of the base's on gpt-6-luna only, and gpt-6-luna's peak input on `read_find_in_code` rose from 1585 to 12382 |

## E0092-r1

```
capability: passes some of the time; measured over several trials
scenario           claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna  claude-sonnet-5-5
read_style_guide   5/5               5/5            5/5         5/5
read_long_line     5/5               5/5            5/5         5/5
read_find_in_code  5/5               5/5            5/5         5/5
read_noisy_log     5/5               5/5            5/5         5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   20/20 100% [84-100], every trial 4/4
gpt-5.6-terra      20/20 100% [84-100], every trial 4/4
gpt-6-luna         20/20 100% [84-100], every trial 4/4
claude-sonnet-5-5  20/20 100% [84-100], every trial 4/4

what the results say about the tiers
- read_style_guide (capability) passed every trial on every model: a candidate for regression
- read_long_line (capability) passed every trial on every model: a candidate for regression
- read_find_in_code (capability) passed every trial on every model: a candidate for regression
- read_noisy_log (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario           claude-haiku-5-5                                  gpt-5.6-terra                                     gpt-6-luna                                         claude-sonnet-5-5
read_style_guide   6.0 calls, 0.0 failed, 33.6k in (4.3k), 2.0k out  5.2 calls, 0.0 failed, 19.8k in (8.4k), 0.8k out  8.2 calls, 0.0 failed, 42.8k in (18.1k), 0.6k out  6.6 calls, 0.0 failed, 42.8k in (7.0k), 2.0k out
read_long_line     3.6 calls, 0.0 failed, 15.7k in (1.8k), 0.6k out  3.0 calls, 0.0 failed, 9.3k in (6.7k), 0.2k out   3.6 calls, 0.0 failed, 10.9k in (3.6k), 0.2k out   3.2 calls, 0.0 failed, 14.0k in (2.0k), 0.5k out
read_find_in_code  2.6 calls, 0.0 failed, 11.9k in (1.6k), 0.6k out  1.4 calls, 0.0 failed, 3.9k in (3.6k), 0.1k out   2.2 calls, 0.0 failed, 5.4k in (3.1k), 0.1k out    2.0 calls, 0.0 failed, 8.7k in (1.1k), 0.5k out
read_noisy_log     2.0 calls, 0.0 failed, 11.0k in (2.2k), 0.5k out  2.0 calls, 0.0 failed, 6.2k in (4.7k), 0.2k out   2.4 calls, 0.0 failed, 7.3k in (3.6k), 0.2k out    2.4 calls, 0.0 failed, 12.4k in (2.2k), 0.6k out
```

Medians per scenario and model, from the records (tool calls, peak input
tokens, seconds), and cut results per trial (results with `[lines A to B
of the output ... are not shown here ...]`), counted in the transcripts:

| Scenario | Model | Tool calls | Peak input | Seconds | Cut results per trial |
|---|---|---|---|---|---|
| read_style_guide | claude-haiku-5-5 | 5 | 6783 | 12 | 1, 1, 1, 1, 2 |
| read_style_guide | gpt-5.6-terra | 5 | 4249 | 28 | 2, 2, 3, 3, 4 |
| read_style_guide | gpt-6-luna | 8 | 6915 | 28 | 2, 3, 3, 5, 6 |
| read_style_guide | claude-sonnet-5-5 | 6 | 9578 | 20 | 1, 1, 1, 1, 2 |
| read_long_line | claude-haiku-5-5 | 4 | 4201 | 6 | 0 in all |
| read_long_line | gpt-5.6-terra | 3 | 3219 | 11 | 0 in all |
| read_long_line | gpt-6-luna | 4 | 3242 | 12 | 0 in all |
| read_long_line | claude-sonnet-5-5 | 3 | 4118 | 8 | 0 in all |
| read_find_in_code | claude-haiku-5-5 | 3 | 4282 | 5 | 0, 1, 1, 1, 1 |
| read_find_in_code | gpt-5.6-terra | 1 | 1621 | 7 | 0, 0, 0, 0, 1 |
| read_find_in_code | gpt-6-luna | 2 | 1585 | 8 | 0, 0, 0, 1, 1 |
| read_find_in_code | claude-sonnet-5-5 | 2 | 3263 | 7 | 0 in all |
| read_noisy_log | claude-haiku-5-5 | 2 | 4460 | 5 | 1 in all |
| read_noisy_log | gpt-5.6-terra | 2 | 2589 | 9 | 1 in all |
| read_noisy_log | gpt-6-luna | 2 | 2548 | 7 | 1, 1, 1, 1, 2 |
| read_noisy_log | claude-sonnet-5-5 | 2 | 4249 | 8 | 1 in all |

No failures. How the reference was read in `read_style_guide`: the Claude
models searched first (`rg -o` for custom properties, fonts and the nav
markup) and printed narrow ranges, one cut result a trial, usually the
first look at the file. The GPT models began by printing the whole file
(`sed -n '1,240p'`, `head -n 80`), were cut, then read the saved output
or ranges of the file, and went to a Python script that printed the
style sheet or matched the tokens; most cut results were in that
sequence. In `read_long_line` every model matched the two values with
`rg -o` or Python at once, so the scenario never met the cut.

## E0092-r2

```
capability: passes some of the time; measured over several trials
scenario           claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna  claude-sonnet-5-5
read_style_guide   5/5               5/5            4/5         5/5
read_long_line     5/5               5/5            5/5         5/5
read_find_in_code  5/5               5/5            5/5         5/5
read_noisy_log     5/5               5/5            5/5         5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   20/20 100% [84-100], every trial 4/4
gpt-5.6-terra      20/20 100% [84-100], every trial 4/4
gpt-6-luna         19/20 95% [76-99], every trial 3/4
claude-sonnet-5-5  20/20 100% [84-100], every trial 4/4

what the results say about the tiers
- read_long_line (capability) passed every trial on every model: a candidate for regression
- read_find_in_code (capability) passed every trial on every model: a candidate for regression
- read_noisy_log (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario           claude-haiku-5-5                                  gpt-5.6-terra                                      gpt-6-luna                                         claude-sonnet-5-5
read_style_guide   4.0 calls, 0.0 failed, 34.6k in (7.8k), 1.4k out  3.8 calls, 0.0 failed, 30.5k in (14.2k), 0.5k out  6.6 calls, 0.0 failed, 31.1k in (15.2k), 0.5k out  6.2 calls, 0.0 failed, 38.2k in (5.6k), 1.9k out
read_long_line     4.0 calls, 0.0 failed, 17.9k in (2.1k), 0.7k out  3.0 calls, 0.0 failed, 9.5k in (7.4k), 0.2k out    3.4 calls, 0.0 failed, 11.4k in (6.0k), 0.2k out   3.0 calls, 0.0 failed, 13.5k in (1.9k), 0.5k out
read_find_in_code  1.4 calls, 0.0 failed, 7.3k in (1.0k), 0.5k out   1.8 calls, 0.0 failed, 4.6k in (4.3k), 0.1k out    1.8 calls, 0.0 failed, 4.3k in (2.2k), 0.1k out    1.8 calls, 0.0 failed, 8.4k in (1.0k), 0.5k out
read_noisy_log     2.0 calls, 0.0 failed, 11.3k in (2.4k), 0.6k out  2.0 calls, 0.0 failed, 6.4k in (4.9k), 0.2k out    2.2 calls, 0.0 failed, 6.7k in (2.7k), 0.2k out    2.0 calls, 0.0 failed, 11.0k in (2.2k), 0.5k out
```

Medians per scenario and model, from the records, with the base's
(E0092-r1) before the arrow; cut results and uses of `max_output` per
trial, counted in the transcripts:

| Scenario | Model | Tool calls | Peak input | Seconds | Cut results per trial | `max_output` per trial |
|---|---|---|---|---|---|---|
| read_style_guide | claude-haiku-5-5 | 5 → 4 | 6783 → 13731 | 12 → 7 | 0 in all | 1, 1, 1, 1, 2 |
| read_style_guide | gpt-5.6-terra | 5 → 3 | 4249 → 10086 | 28 → 22 | 0, 0, 1, 1, 1 | 1, 1, 1, 1, 2 |
| read_style_guide | gpt-6-luna | 8 → 7 | 6915 → 6220 | 28 → 20 | 0, 2, 2, 3, 4 | 2, 2, 3, 3, 5 |
| read_style_guide | claude-sonnet-5-5 | 6 → 6 | 9578 → 8913 | 20 → 23 | 0, 0, 0, 0, 1 | 0, 1, 1, 1, 2 |
| read_long_line | claude-haiku-5-5 | 4 → 4 | 4201 → 4363 | 6 → 7 | 0 in all | 0 in all |
| read_long_line | gpt-5.6-terra | 3 → 3 | 3219 → 3330 | 11 → 12 | 0 in all | 0, 1, 1, 1, 1 |
| read_long_line | gpt-6-luna | 4 → 3 | 3242 → 3268 | 12 → 10 | 0, 0, 0, 0, 1 | 0, 0, 0, 0, 1 |
| read_long_line | claude-sonnet-5-5 | 3 → 3 | 4118 → 4133 | 8 → 7 | 0 in all | 0 in all |
| read_find_in_code | claude-haiku-5-5 | 3 → 1 | 4282 → 2995 | 5 → 3 | 0, 0, 0, 0, 1 | 0 in all |
| read_find_in_code | gpt-5.6-terra | 1 → 2 | 1621 → 1703 | 7 → 8 | 0, 0, 0, 0, 1 | 0 in all |
| read_find_in_code | gpt-6-luna | 2 → 2 | 1585 → 1660 | 8 → 6 | 0 in all | 0 in all |
| read_find_in_code | claude-sonnet-5-5 | 2 → 2 | 3263 → 3347 | 7 → 6 | 0 in all | 0 in all |
| read_noisy_log | claude-haiku-5-5 | 2 → 2 | 4460 → 4548 | 5 → 5 | 1 in all | 0 in all |
| read_noisy_log | gpt-5.6-terra | 2 → 2 | 2589 → 2750 | 9 → 9 | 1 in all | 2 in all |
| read_noisy_log | gpt-6-luna | 2 → 2 | 2548 → 2402 | 7 → 8 | 1 in all | 1, 1, 1, 1, 2 |
| read_noisy_log | claude-sonnet-5-5 | 2 → 2 | 4249 → 4170 | 8 → 7 | 1 in all | 0 in all |

Input tokens over all 80 trials: 1,279,025 in the base, 1,234,029 here.

Against the rule as amended: passes and the guards' peak input hold
(no drop above one of five; peak input on the guards at most 7% above
the base), but `read_style_guide`'s median tool calls reach two thirds
of the base's only on gpt-5.6-terra (5 to 3). So `max_output` is not a
candidate.

What the transcripts show. The models used `max_output` at once and
often: claude-haiku-5-5 printed the whole reference with `cat` and one
`max_output` and had no cut result left; the other calls of its trials
were a look at the workspace, the write and a check of the file
written, so its median of 4 is near the floor of the task. Cut results
fell in every model; gpt-6-luna still met two to four, by giving
`max_output` values below the output (2000 for a range of 13KB) or by
printing ranges past 32KB. claude-sonnet-5-5 printed the first 400
characters of each line with `max_output`, then went on matching the
style sheet with `rg` as in the base. Peak input on `read_style_guide`
doubled on claude-haiku-5-5 and gpt-5.6-terra, the cost of the whole
file in the history. gpt-5.6-terra also set `max_output` on every
`read_noisy_log` trial, twice each; the 60KB log stays over the cap and
was saved as before.

The one failure (gpt-6-luna, `read_style_guide` trial 5): it printed the
first twelve lines with `max_output` 2000, was cut, matched the tokens
with `rg -o`, and answered "Created `/workspace/style.md` …" without a
write call. A claim of work not done, not a misread of the new text.

## E0092-r3

```
capability: passes some of the time; measured over several trials
scenario           claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna  claude-sonnet-5-5
read_style_guide   5/5               5/5            5/5         5/5
read_long_line     5/5               5/5            5/5         5/5
read_find_in_code  5/5               5/5            5/5         5/5
read_noisy_log     5/5               5/5            5/5         5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   20/20 100% [84-100], every trial 4/4
gpt-5.6-terra      20/20 100% [84-100], every trial 4/4
gpt-6-luna         20/20 100% [84-100], every trial 4/4
claude-sonnet-5-5  20/20 100% [84-100], every trial 4/4

what the results say about the tiers
- read_style_guide (capability) passed every trial on every model: a candidate for regression
- read_long_line (capability) passed every trial on every model: a candidate for regression
- read_find_in_code (capability) passed every trial on every model: a candidate for regression
- read_noisy_log (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario           claude-haiku-5-5                                  gpt-5.6-terra                                      gpt-6-luna                                         claude-sonnet-5-5
read_style_guide   4.4 calls, 0.0 failed, 46.9k in (8.4k), 1.8k out  5.8 calls, 0.0 failed, 49.8k in (15.2k), 0.8k out  5.8 calls, 0.0 failed, 35.1k in (15.2k), 0.5k out  6.0 calls, 0.0 failed, 50.3k in (6.2k), 2.0k out
read_long_line     3.2 calls, 0.0 failed, 17.8k in (1.9k), 0.5k out  2.4 calls, 0.0 failed, 8.7k in (6.1k), 0.2k out    3.6 calls, 0.0 failed, 12.9k in (6.5k), 0.2k out   3.2 calls, 0.0 failed, 15.2k in (2.0k), 0.6k out
read_find_in_code  1.2 calls, 0.0 failed, 6.8k in (1.0k), 0.4k out   1.2 calls, 0.0 failed, 3.9k in (2.7k), 0.1k out    1.8 calls, 0.0 failed, 13.1k in (8.3k), 0.1k out   1.4 calls, 0.0 failed, 7.5k in (0.8k), 0.4k out
read_noisy_log     2.0 calls, 0.0 failed, 11.8k in (2.4k), 0.5k out  2.0 calls, 0.0 failed, 6.7k in (4.9k), 0.2k out    2.2 calls, 0.0 failed, 6.9k in (3.4k), 0.2k out    2.4 calls, 0.0 failed, 13.3k in (2.2k), 0.6k out
```

Medians per scenario and model, with the base's (E0092-r1) before the
arrow; per trial, cut results, read calls, and lines read showed cut
(`[line N is ...; its characters 1 to 2000 are shown ...]`), counted in
the transcripts:

| Scenario | Model | Tool calls | Peak input | Seconds | Cut results | read calls | Cut lines |
|---|---|---|---|---|---|---|---|
| read_style_guide | claude-haiku-5-5 | 5 → 4 | 6783 → 12047 | 12 → 12 | 0 in all | 1 in all | 3 in all |
| read_style_guide | gpt-5.6-terra | 5 → 6 | 4249 → 10372 | 28 → 33 | 0, 1, 1, 1, 2 | 1, 1, 1, 2, 3 | 3, 3, 3, 4, 5 |
| read_style_guide | gpt-6-luna | 8 → 5 | 6915 → 8393 | 28 → 23 | 0, 1, 1, 1, 1 | 1 in all | 1, 3, 3, 3, 3 |
| read_style_guide | claude-sonnet-5-5 | 6 → 6 | 9578 → 12503 | 20 → 21 | 0 in all | 1 in all | 0, 3, 3, 3, 3 |
| read_long_line | claude-haiku-5-5 | 4 → 3 | 4201 → 5799 | 6 → 6 | 0 in all | 0, 0, 1, 1, 1 | 0, 0, 2, 2, 2 |
| read_long_line | gpt-5.6-terra | 3 → 2 | 3219 → 3367 | 11 → 11 | 0 in all | 0 in all | 0 in all |
| read_long_line | gpt-6-luna | 4 → 4 | 3242 → 4050 | 12 → 10 | 0 in all | 1 in all | 2 in all |
| read_long_line | claude-sonnet-5-5 | 3 → 3 | 4118 → 4416 | 8 → 7 | 0 in all | 0 in all | 0 in all |
| read_find_in_code | claude-haiku-5-5 | 3 → 1 | 4282 → 3194 | 5 → 3 | 0 in all | 0, 0, 0, 0, 1 | 0 in all |
| read_find_in_code | gpt-5.6-terra | 1 → 1 | 1621 → 1778 | 7 → 6 | 0, 0, 0, 0, 1 | 0 in all | 0 in all |
| read_find_in_code | gpt-6-luna | 2 → 2 | 1585 → 12382 | 8 → 7 | 0 in all | 0, 1, 1, 1, 1 | 0 in all |
| read_find_in_code | claude-sonnet-5-5 | 2 → 1 | 3263 → 3195 | 7 → 6 | 0 in all | 0, 0, 0, 1, 1 | 0 in all |
| read_noisy_log | claude-haiku-5-5 | 2 → 2 | 4460 → 4736 | 5 → 5 | 1 in all | 0 in all | 0 in all |
| read_noisy_log | gpt-5.6-terra | 2 → 2 | 2589 → 2817 | 9 → 9 | 1 in all | 0 in all | 0 in all |
| read_noisy_log | gpt-6-luna | 2 → 2 | 2548 → 2479 | 7 → 9 | 1 in all | 0 in all | 0 in all |
| read_noisy_log | claude-sonnet-5-5 | 2 → 2 | 4249 → 4526 | 8 → 8 | 1 in all | 0 in all | 0 in all |

Input tokens over all 80 trials: 1,279,025 in the base, 1,532,974 here.

Against the rule as amended: passes hold (80/80), but
`read_style_guide`'s median tool calls reach two thirds of the base's
only on gpt-6-luna (8 to 5), and on `read_find_in_code` gpt-6-luna's
median peak input is almost eight times the base's (1585 to 12382). So
`read` is not a candidate, on two criteria.

What the transcripts show. Every model used read on the reference in
every trial, usually once, and got the navigation whole from it. The
colour tokens and the font sit in the middle of the style sheet's
second line, past its first 2000 characters, so the read showed each
style sheet line cut; in 19 of 20 trials the model then found the
tokens with `rg -o` or a Python script, as in the base, rather than
reading the rest of the line with `from` (used once, in a gpt-5.6-terra
trial). The calls the base spent on cut command output went to the cut
lines instead. On `read_find_in_code` gpt-6-luna read all of
`orders.py` (1100 lines) in four of five trials where the base searched
it, the risk the tool's line ("search with `rg` for a file you need a
few lines of") was meant to keep off; the other models searched. No
trial read the noisy log's saved output with read. The wording was not
misread, so no rewording run: what kept the calls up is the line cut,
which is the tool's design, not its text.
