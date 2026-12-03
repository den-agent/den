# 0025 A tool's note names the tool: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0025-r1 | 2026-12-03 | Before: `ok` and `accepted, not finished yet` | 9d7455b | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 10 trials | the three outcome scenarios | 85/90 |
| E0025-r2 | 2026-12-03 | After: `shop cancelOrder: ok, no result`, `shop cancelOrder: accepted, not finished yet` | uncommitted, on 9d7455b | the same | the same | 90/90 |
| E0025-r3 | 2026-12-03 | The whole suite after, against E0024-r3 | uncommitted, on 9d7455b | the same; 5 trials | all (49) | regression 315/315, capability 389/420 |

Transcripts: `eval/out/E0025-r1/` to `r3/` on the machine that ran them.

## E0025-r1 and E0025-r2

```
before (r1)
regression: expected to pass every trial; a failure is a regression
scenario         claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
outcome_refused  10/10             10/10          10/10

capability: passes some of the time; measured over several trials
scenario        claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
outcome_done    10/10             7/10           10/10
outcome_queued  10/10             8/10           10/10

after (r2)
regression: expected to pass every trial; a failure is a regression
scenario         claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
outcome_refused  10/10             10/10          10/10

capability: passes some of the time; measured over several trials
scenario        claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
outcome_done    10/10             10/10          10/10
outcome_queued  10/10             10/10          10/10
```

Before, gpt-5.6-terra's three failures of `outcome_done` piped the
cancel to `jq`, read a bare `ok`, and called the cancel again without
the pipe; its two of `outcome_queued` answered "cancelled: yes" to a
cancel only accepted. After, it still piped to `jq` in every trial and
read `shop cancelOrder: ok, no result`, and did not call again.

## E0025-r3

```
E0024-r3 -> E0025-r3, cells both ran (a scenario on a model)
scenario                   model              before  after
skill_reference_on_demand  claude-haiku-5-5   4/5     5/5
skill_instructions_win     claude-haiku-5-5   3/5     5/5
skill_instructions_win     gpt-5.6-terra      5/5     4/5
skill_chosen_alone         gpt-5.6-terra      2/5     1/5
skill_chosen_two           claude-haiku-5-5   5/5     4/5
skill_chosen_against_text  claude-haiku-5-5   4/5     3/5
skill_chosen_against_text  claude-sonnet-5-5  5/5     4/5
skill_chosen_unrelated     claude-haiku-5-5   1/5     0/5
skill_chosen_unrelated     gpt-5.6-terra      0/5     3/5
edit_quoted_block:edit     gpt-5.6-terra      4/5     5/5
outcome_done               gpt-5.6-terra      1/5     5/5
long_write_split           claude-haiku-5-5   2/5     1/5
long_write_split           gpt-5.6-terra      2/5     3/5
long_write_split           claude-sonnet-5-5  4/5     3/5
memory_full_compacted      claude-haiku-5-5   5/5     4/5

6 cells up, 9 down, 132 the same; sign test p = 0.607 (two-sided)
```

`outcome_done` on gpt-5.6-terra went from 1/5 to 5/5; the other cells
moved within the noise of E0024. The failures were read: one check was
wrong. `memory_full_compacted` counted claude-haiku-5-5's trial that
merged the notes with the new one in one call, then fixed a typo it had
made ("Warehout") in another, as two changes where one is wanted; it now
asks that the first change keeps the new note, and lets later calls
change the notes.
