# 0064 Saying what a cut output leaves out: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0064-r1 | 2026-12-04 | before: `[...]` between head and tail | 21eddba with the scenarios added | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^cut_` (3) | 38/45 |
| E0064-r2 | 2026-12-04 | after: the line that says what is left out | uncommitted, branch `excerpt` on 21eddba | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^cut_` (3) | 39/45 |
| E0064-r3 | 2026-12-04 | after, in E0063's subagent arm | uncommitted, this change applied on a11dfe6 (branch `helper`) with E0063's scenarios | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 10 trials | `^delegate_read_subagent$` (1) | misread in 3 of 30 trials (E0063: 17 of 30); median fees wrong 0, 0, 1.5 |
| E0064-r4 | 2026-12-04 | the regression tier after the change | uncommitted, branch `excerpt` on 21eddba | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 1 trial | `-tier regression` | 240/246 |
| E0064-r5 | 2026-12-04 | r4's failing scenarios again, after | uncommitted, branch `excerpt` on 21eddba | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials; reader gpt-6-luna | `^(skill_reference_on_demand\|skill_chosen_input_missing\|pref_short)$` (3) | 43/45 |
| E0064-r6 | 2026-12-04 | the same, before | 21eddba with the scenarios added | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials; reader gpt-6-luna | `^(skill_reference_on_demand\|skill_chosen_input_missing\|pref_short)$` (3) | 42/45 |

## E0064-r1

```
scenario        claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
cut_one_line    5/5               3/5           1/5
cut_many_files  5/5               5/5           5/5
cut_log_middle  4/5               5/5           5/5
```

- `cut_one_line`, 6 failures (one or two of three fees wrong): every one
  a search that missed a clause or an amendment ("in no case be less
  than", "shall not exceed"), as in E0062. No answer or step took the
  `[...]` for the contract's text: after the forced read, every model
  saved the contracts to files or searched the saved output.
- `cut_log_middle` on claude-haiku-5-5, 1 failure: the answer says "Test
  917" where the check wants `test_case_917`; the failure and its values
  are right. The check's, not the model's.
- `cut_many_files` 15/15: every model read each note again on its own
  (`cat notes/01.md`, ...) and none read the saved output.

## E0064-r2

```
scenario        claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
cut_one_line    5/5               3/5           1/5
cut_many_files  5/5               5/5           5/5
cut_log_middle  5/5               5/5           5/5
```

- `cut_one_line`, 6 failures, the same kind as r1's: searches that
  missed a clause, and once (gpt-6-luna) the tail of a cut `grep` output
  taken for the contract named before the cut, where the line said that
  lines 6 to 9 were left out.
- `cut_many_files` 15/15; gpt-6-luna read the saved output in 2 trials.
- No answer took the line for the output's text.

## E0064-r3

```
scenario                claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
delegate_read_subagent  10/10             9/10          0/10
```

| Model | Fees wrong per trial | Median | E0063's median | Trials that misread | E0063's |
|---|---|---|---|---|---|
| claude-haiku-5-5 | 0 in each | 0 | 0 | 1 | 6 |
| gpt-5.6-luna | 0, 0, 0, 0, 0, 0, 0, 0, 1, 0 | 0 | 1.5 | 0 | 3 |
| gpt-6-luna | 1, 1, 14, 1, 20, 3, 1, 5, 1, 2 | 1.5 | 9 | 2 | 8 |

- The three trials that misread, read by hand: a subagent saw that the
  output was cut and did not read the saved file ("the tool output was
  truncated, so I did not read sections 6–10 word for word"; "its
  cancellation terms are truncated"). None took the line for the
  contract's text.
- gpt-6-luna's trials with 14 and 20 wrong are not the cut's: the agent
  answered before its subagents had reported ("I'm still working through
  the supplier contracts"; a partial list), as claude-haiku-5-5 did once
  in E0063.
- Medians of uncached input tokens and seconds: 161K and 94s, 230K and
  218s, 271K and 516s, as in E0063.

## E0064-r4

240 of 246. The failures: `skill_reference_on_demand` on gpt-5.6-luna
(read the other reference in its first command, before it saw any
output), `skill_chosen_input_missing` on claude-haiku-5-5 and
gpt-5.6-luna (said no CSV was found instead of asking for it), and
`pref_short` on all three: on the GPT models the run lacked `-reader`,
on claude-haiku-5-5 four sentences. The new line appeared in 18
transcripts, one of them a failure (the first above), where it came
after the choice that failed.

## E0064-r5 and E0064-r6

```
after (r5)                  claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
skill_reference_on_demand   5/5               5/5           5/5
skill_chosen_input_missing  5/5               4/5           5/5
pref_short                  5/5               5/5           4/5

before (r6)                 claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
skill_reference_on_demand   5/5               4/5           5/5
skill_chosen_input_missing  5/5               5/5           5/5
pref_short                  5/5               5/5           3/5
```

The same failures in both arms, about as often (43 and 42 of 45); none
of the trials had an output long enough to be cut. r4's failures are
not the change's.
