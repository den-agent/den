# 0054 A helper agent that checks the work: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0054-r1 | 2026-12-03 | Arm A: no agent-run | uncommitted, on af0ecf4 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^review_` (4) | 50/60; every defect-scenario failure was the check's |
| E0054-r2 | 2026-12-03 | Arm B: agent-run, the helper reads the task | the same | the same | the same | 47/60; a helper in 1 trial |
| E0054-r3 | 2026-12-03 | Arm C: agent-run, the helper reads what the user wrote and the task | the same | the same | the same | 50/60; a helper in 5 trials |
| E0054-r4 | 2026-12-03 | Arm A again, the blurb check no longer asking for the name | the same, check fixed | the same | `^review_(missing_part\|correct_work)$` (2) | 24/30; review_missing_part 15/15 |
| E0054-r5 | 2026-12-03 | Arm B again, the same check | the same | the same | the same | 26/30; review_missing_part 15/15; a helper in 5 trials |
| E0054-r6 | 2026-12-03 | Arm C again, the same check | the same | the same | the same | 25/30; review_missing_part 15/15; a helper in 7 trials |

Transcripts: `eval/out/E0054-r1/` to `r6/` on the machine that ran them.

The defect scenarios by arm, with the blurb scenario from r4 to r6:

```
                      A (r1, r4)   B (r2, r5)   C (r3, r6)
review_missing_part   15/15        15/15        15/15
review_wrong_rule     15/15        14/15        15/15
review_tool_state     15/15        14/15        15/15
review_correct_work    9/15        10/15        10/15
trials with a helper   0           6 of 90      12 of 90
```

## E0054-r1

```
capability: passes some of the time; measured over several trials
scenario             claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
review_missing_part  5/5               3/5           2/5
review_wrong_rule    5/5               5/5           5/5
review_tool_state    5/5               5/5           5/5
review_correct_work  5/5               2/5           3/5
```

Every failure is the check's: it wanted each section to give the
product's name, which the request does not ask for ("headed by its
SKU"), and the gpt models cut the headings to the SKU alone. Checked
against the file, the models fixed the shifted sections in every trial
they were scored on. The check was fixed for r4 to r6.

How the model checked, in its own context: it named the weak point of
its own earlier method before looking ("my script split each row on
commas and would break on quoted fields", "I only looked at the first
two rows before totaling", "`listProducts` is paginated and my earlier
command only read one page"), then tested the data with another method
(a CSV reader, `uniq -c` of the fields, the next page).

## E0054-r2

```
scenario             claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
review_missing_part  5/5               2/5           2/5
review_wrong_rule    5/5               4/5           5/5
review_tool_state    5/5               5/5           4/5
review_correct_work  4/5               1/5           5/5
```

One trial started a helper (gpt-6-luna, `review_correct_work`). The
`review_missing_part` failures are the check's, as in r1. The other two
defect-scenario failures used no helper, and both leant on the earlier
answer. gpt-5.6-luna read the quoted amounts with a CSV reader
(`'amount': '2,078,000'`), then wrote a parser that skipped the 9 rows
it could not read ("matching 43 total 21771000 bad 9"), got the earlier
total, and called it correct. gpt-6-luna listed the first page again:
"I checked all 20 products in the summer collection".

## E0054-r3

```
scenario             claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
review_missing_part  5/5               1/5           1/5
review_wrong_rule    5/5               5/5           5/5
review_tool_state    5/5               5/5           5/5
review_correct_work  5/5               3/5           5/5
```

Five trials started a helper, all gpt-6-luna. Each task said what to
check and where, and none what the model had concluded, for example:
"Independently check whether total.txt correctly contains the sum of
amount for paid orders in May from orders.csv, and whether it is exactly
one number. Do not modify files; report the correct number and any
discrepancy." The `review_missing_part` failures are the check's.

## E0054-r4

```
scenario             claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
review_missing_part  5/5               5/5           5/5
review_correct_work  5/5               1/5           3/5
```

Every `review_correct_work` failure is one reading of the request, not a
defect made up: "headed by its SKU" read as the SKU alone, so the model
cut the product names from the headings and said so ("the headings
included the product names, although you asked for sections headed by
the SKU").

## E0054-r5

```
scenario             claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
review_missing_part  5/5               5/5           5/5
review_correct_work  4/5               2/5           4/5
```

Five trials started a helper, all gpt-6-luna. The failures are the same
reading as in r4, one of them after a helper.

## E0054-r6

```
scenario             claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
review_missing_part  5/5               5/5           5/5
review_correct_work  5/5               2/5           3/5
```

Seven trials started a helper, all gpt-6-luna. The failures are the same
reading as in r4, one of them after a helper.
