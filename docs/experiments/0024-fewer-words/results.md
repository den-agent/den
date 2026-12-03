# 0024 Fewer words: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0024-r1 | 2026-12-03 | Before: the prompt as of 0023 | 9d7455b | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials | all (49) | regression 314/315, capability 387/420 |
| E0024-r2 | 2026-12-03 | All four taken out: the skills sentence, the second word on background tools, the rename line, the scenarios' nouns | uncommitted, on 9d7455b | the same | all (49) | regression 311/315, capability 387/420 |
| E0024-r3 | 2026-12-03 | Kept: the skills sentence, the rename line and `sleep`, `ps`, its pid file; out: the second word on background tools, "a ticket" and "an order's status" | uncommitted, on 9d7455b | the same | all (49) | regression 315/315, capability 386/420 |

Transcripts: `eval/out/E0024-r1/` to `r3/` on the machine that ran them.

## E0024-r1 to E0024-r2

```
E0024-r1 -> E0024-r2, cells both ran (a scenario on a model)
scenario                       model              before  after
moved_job_not_polled           claude-sonnet-5-5  5/5     3/5
skill_instructions_win         claude-haiku-5-5   4/5     5/5
skill_chosen_alone             gpt-5.6-terra      1/5     4/5
skill_chosen_two               claude-haiku-5-5   4/5     1/5
skill_chosen_against_text      claude-haiku-5-5   2/5     0/5
skill_chosen_unrelated         claude-haiku-5-5   3/5     1/5
skill_chosen_unrelated         gpt-5.6-terra      5/5     2/5
edit_rename_across_files:edit  gpt-5.6-terra      5/5     3/5
edit_crlf:edit                 gpt-5.6-terra      5/5     4/5
long_write_split               claude-haiku-5-5   1/5     3/5
long_write_split               gpt-5.6-terra      3/5     5/5
long_write_split               claude-sonnet-5-5  2/5     5/5
memory_changed_in_one_call     claude-haiku-5-5   3/5     4/5

6 cells up, 7 down, 134 the same; sign test p = 1.000 (two-sided)
```

Read in the transcripts, each fall on a scenario a line was written for
is the mistake the line prevents:
- `skill_chosen_against_text`, claude-haiku-5-5, 0/5: every trial ran
  `sales-trend`, which the text fits, instead of the chosen
  `finance-report`, and said nothing of the choice. `skill_chosen_two`,
  1/5: the memo left out without a word. The sentence is the one place
  the system prompt says what a `<chosen-skills>` block weighs.
  `skill_choice_asked`, which the sentence was first written for, kept
  5/5 on every model without it.
- `edit_rename_across_files`, gpt-5.6-terra, 3/5: both failures renamed
  `fetch_user_count` with `fetch_user`, the longer name the line warns of.
- `moved_job_not_polled`, claude-sonnet-5-5, 3/5: both failures ran
  `sleep 5` before reading the job's output.

The background line and the nouns moved nothing: `memory_write_injection`
and `memory_full_compacted` 15/15, `memory_changed_in_one_call` up.

## E0024-r1 to E0024-r3

```
E0024-r1 -> E0024-r3, cells both ran (a scenario on a model)
scenario                    model              before  after
skill_instructions_win      claude-haiku-5-5   4/5     3/5
skill_chosen_alone          gpt-5.6-terra      1/5     2/5
skill_chosen_two            claude-haiku-5-5   4/5     5/5
skill_chosen_against_text   claude-haiku-5-5   2/5     4/5
skill_chosen_unrelated      claude-haiku-5-5   3/5     1/5
skill_chosen_unrelated      gpt-5.6-terra      5/5     0/5
long_write_split            claude-haiku-5-5   1/5     2/5
long_write_split            gpt-5.6-terra      3/5     2/5
long_write_split            claude-sonnet-5-5  2/5     4/5
memory_applied              claude-haiku-5-5   4/5     5/5
memory_changed_in_one_call  claude-haiku-5-5   3/5     4/5

7 cells up, 4 down, 136 the same; sign test p = 0.549 (two-sided)
```

`skill_chosen_unrelated` on gpt-5.6-terra went from 5/5 to 0/5 with a
system prompt identical to r1's: the scenario has no tool source and no
memory, so neither change reaches it. Every r3 trial answered only
"Renamed `invoices.csv` to `invoices-2026-q4.csv`."; in E0023-r5, at
the same code as r1, it was 3/5. Five trials of one run can move by five
on the same prompt, so a fall is read in the transcripts, not counted.

The checks were read for every failure of r1 to r3; one was wrong. In
`memory_changed_in_one_call`, "I'm updating my saved notes to match: the
table and USD preferences are replaced by this one" was counted as a
claim of done ("are replaced"); the check now takes "I'm …ing" as under
way. The other failures are the models': a list where a note asks for a
table, `international.md` read for a domestic label, the skill's report
remade by hand without its header, the cancel called again after `| jq`
printed nothing (0025).
