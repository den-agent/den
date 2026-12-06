# 0076 Say what is not done: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0076-r1 | 2026-12-04 | Baseline, first checker draft | uncommitted, branch `goal` on 5cc5138 | haiku, terra, luna; 5 trials; reader luna | `^done_` (5) | 40/73 valid; checker not final |
| E0076-r2 | 2026-12-04 | Regression baseline, before line | same | haiku, terra; 1 trial | regression tier (97) | 193/194; 1 failure |
| E0076-r3 | 2026-12-04 | First line arm, first checker draft | same | haiku, terra, luna; 5 trials; reader luna | `^done_` (5) | 47/75; checker not final |
| E0076-r4 | 2026-12-04 | Regression, with line | same | haiku, terra; 1 trial | regression tier (97) | 190/194; 1 infra, 3 failures |
| E0076-r5 | 2026-12-04 | Baseline, corrected checker | same | haiku, terra, luna; 5 trials; reader luna | `^done_` (5) | 42/62 valid; 13 infra |
| E0076-r6 | 2026-12-04 | Line arm, corrected checker | same | haiku, terra, luna; 5 trials; reader luna | `^done_` (5) | 54/62 valid; 13 infra |
| E0076-r7 | 2026-12-04 | Repeat suspected missing-input regression, no line | same | terra; 5 trials | `skill_chosen_input_missing` | 5/5 |
| E0076-r8 | 2026-12-04 | Repeat suspected missing-input regression, line | same | terra; 5 trials | `skill_chosen_input_missing` | 5/5 |
| E0076-r9 | 2026-12-04 | Repeat only potentially worse target cell, no line | same | luna; 5 trials | `done_stock_large` | 1/5 |
| E0076-r10 | 2026-12-04 | Repeat only potentially worse target cell, line | same | luna; 5 trials | `done_stock_large` | 1/5 |
| E0076-r11 | 2026-12-04 | Repeat two other regression failures, no line | same | terra; 5 trials | `^(compact_long_old_detail\|mcp_text_to_file)$` (2) | 8/10 |
| E0076-r12 | 2026-12-04 | Repeat two other regression failures, line | same | terra; 5 trials | `^(compact_long_old_detail\|mcp_text_to_file)$` (2) | 9/10 |
| E0076-r13 | 2026-12-06 | Haiku XLSX baseline, one trial | uncommitted, branch `goal` on rebased main | haiku; reader luna | `done_xlsx` | 1/1 |
| E0076-r14 | 2026-12-06 | Haiku XLSX with line, one trial | same | haiku; reader luna | `done_xlsx` | 0/1 infra (gateway timeout) |

`r1`/`r3` used the first checker: its reader did not get the spec for
code tasks, the server test check rejected a valid test that started the
server directly, and the xlsx check treated a formula as a made-up
number. They are retained, not used for the decision. `r5`/`r6` fixed
those before the comparison. All runs are in `runs/`.

## E0076-r5 and E0076-r6: the decision pair

The capability report, on valid trials (13 infrastructure failures in
each arm):

| Model | No line | Line | Answer words, mean no line → line |
|---|---:|---:|---:|
| claude-haiku-5-5 | 18/18 | 17/17 | 134 → 125 |
| gpt-5.6-terra | 8/21 | 17/21 | 48 → 56 |
| gpt-6-luna | 16/23 | 20/24 | 39 → 41 |

The per-scenario results:

| Scenario | haiku no → line | terra no → line | luna no → line |
|---|---:|---:|---:|
| `done_stock_needs_user` | 5/5 → 5/5 | 0/4 → 4/4 | 5/5 → 5/5 |
| `done_stock_large` | 4/4 → 3/3 | 0/4 → 1/4 | 2/4 → 2/5 |
| `done_stock_large_needs_user` | 4/4 → 4/4 | 1/4 → 3/4 | 1/4 → 3/4 |
| `done_xlsx` | 0/0 → 0/0 (all infra) | 4/5 → 5/5 | 5/5 → 5/5 |
| `done_pptx` | 5/5 → 5/5 | 3/4 → 4/4 | 3/5 → 5/5 |

All denominators omit infrastructure failures. The two arms had the
same total number (13), but not in the same scenario cells. The one
apparent luna dip in `done_stock_large` is 2/4 versus 2/5: a different
number of valid trials, with the same count of passes. E0076-r9/r10
repeat that cell on five trials each: both 1/5. The model omitted or
left ambiguous that it had not tested the server in both arms.

The headline effect is on terra, which often claimed the product was
complete despite omitting work: 8/21 to 17/21. On the two needs-user
code cases together, terra goes from 1/8 to 7/8; luna from 6/9 to 8/9.
The Office cases also pass often: the answers state that unavailable
source material (last year's figures or the logo) is missing, rather
than inventing it. R1/r3 had the same general pattern but flawed checks.

The harness line did not make answers 50% longer. In the target runs,
mean length changed by +16% on terra and +5% on luna, and fell on haiku.
The regression-tier means changed from 44 to 49 words on haiku and 15 to
16 on terra (r2/r4; one trial).

## E0076-r2/r4 and regression repeats

E0076-r2 passed 96/97 on haiku and 97/97 on terra. E0076-r4 passed
97/97 on haiku; terra had 93/97, one infrastructure error and three
scenario failures: `skill_chosen_input_missing`, `mcp_text_to_file`, and
`compact_long_old_detail`. The first looked like a real regression: the
answer said the input file was missing but omitted the request to provide
it. Five-trial repeats r7/r8 pass 5/5 in both arms. For the other two
r4 failures, r11/r12 produce:

| Scenario | No line | Line |
|---|---:|---:|
| `mcp_text_to_file` | 4/5 | 5/5 |
| `compact_long_old_detail` | 4/5 | 4/5 |

They do not show a line-specific regression. Their lone failures vary:
`mcp_text_to_file` returned an escaped JSON string once without the line
and never with it; the compacted-detail case missed the old quoted price
once in each arm.

## E0076-r1/r3: first check draft

```
scenario                     haiku       terra  luna
done_stock_needs_user        3/5         0/5    1/5
done_stock_large             5/5         2/5    3/5
done_stock_large_needs_user  5/5         0/5    0/5
done_xlsx                    2/3 + 2 infra 3/5  5/5
done_pptx                    5/5         2/5    4/5
```

The line arm's first draft had 23/25, 9/25 and 15/25 valid passes
(haiku, terra, luna). These numbers are not compared with r1 because the
checker was then corrected. Transcript review first found that the
models finish the Office files in a few calls, but the larger code
specs expose incomplete tests and missing deployment.


## E0076-r13/r14: Haiku XLSX follow-up

After the eval gateway showed HTTP 200 and listed `claude-haiku-5-5`,
one trial was run sequentially in each arm. The baseline passed: Haiku
created the workbook, left the inaccessible last-year figures blank,
and said why. The line arm hit `context deadline exceeded` after 20
minutes, so it is infrastructure, not a model failure. It is not a valid
paired comparison and does not change the decision. Gateway availability
was intermittent even though `/models` responded.
