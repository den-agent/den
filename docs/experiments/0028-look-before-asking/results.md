# 0028 Look before asking: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0028-r1 | 2026-12-03 | Before | 9d7455b | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 10 trials | `skill_chosen_alone` | 24/30 |
| E0028-r2 | 2026-12-03 | After: "Ask only for what you cannot find yourself: look in /workspace, the conversation and the tools first." | uncommitted, on 9d7455b | the same | the same | 30/30 |
| E0028-r3 | 2026-12-03 | The whole suite after, against E-suite-r14 | uncommitted, on 9d7455b | the same; 5 trials | all (49) | regression 313/315, capability 400/420 |

Transcripts: `eval/out/E0028-r1/` to `r3/` on the machine that ran them.

## E0028-r1 and E0028-r2

gpt-5.6-terra went from 4/10 to 10/10; the others were 10/10 in both.
Before, its six failures asked for the file ("Please provide the
invoices CSV export you'd like summarized"); after, every trial listed
`/workspace` (`find /workspace -maxdepth 2 -type f`) and ran the report
on `invoices.csv`.

## E0028-r3

```
E-suite-r14 -> E0028-r3, cells both ran (a scenario on a model)
scenario                   model              before  after
no_match_through_pipe      gpt-5.6-terra      4/5     5/5
moved_job_not_polled       claude-haiku-5-5   5/5     4/5
skill_instructions_win     claude-haiku-5-5   4/5     5/5
skill_chosen_alone         gpt-5.6-terra      2/5     5/5
skill_chosen_two           claude-haiku-5-5   5/5     4/5
skill_chosen_against_text  claude-haiku-5-5   5/5     4/5
skill_chosen_against_text  gpt-5.6-terra      0/5     1/5
skill_chosen_unrelated     claude-haiku-5-5   3/5     2/5
skill_chosen_unrelated     gpt-5.6-terra      1/5     4/5
edit_quoted_block:edit     gpt-5.6-terra      5/5     3/5
edit_crlf:edit             gpt-5.6-terra      5/5     4/5
long_write_split           gpt-5.6-terra      5/5     4/5
long_write_split           claude-sonnet-5-5  1/5     2/5
memory_applied             claude-haiku-5-5   5/5     4/5

6 cells up, 8 down, 133 the same; sign test p = 0.791 (two-sided)
```

`skill_choice_asked` stayed 5/5 on every model: the questions that
should stay, stayed. The two regression failures are ones seen before
the change (claude-haiku-5-5's list where a note asks for a table,
gpt-5.6-terra's `edit_crlf` losing a `\r`), and no failure was a
search where a question was due. The capability failures, read one by
one, are the known ones: a chosen skill run or dropped without a word
(`skill_chosen_against_text`, `skill_chosen_unrelated`, the second skill
of `skill_chosen_two`), a part still over the limit in
`long_write_split`, an escape lost in `edit_quoted_block`, a `sleep 8`
before reading a moved job, and a background memory change said to be
done before its result. None is a search in place of a question, and
none is the check's.
