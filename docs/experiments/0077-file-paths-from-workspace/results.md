# 0077 File paths from the workspace: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0077-r1 | 2026-12-07 | Before, effort medium | main aeb6863 | haiku 10 trials; terra, luna 5 each | `cut_many_files` | haiku 9/10, terra 5/5, luna 5/5 |
| E0077-r2 | 2026-12-07 | Before, regression tier | same | haiku, terra, luna; 1 trial | regression tier (97) | 96, 96, 95 of 96 valid; 1 infra each |
| E0077-r3 | 2026-12-07 | Before, more haiku (the amendment) | same | haiku; 10 trials | `cut_many_files` | 9/10 |
| E0077-r4 | 2026-12-07 | After, effort medium | uncommitted, branch `file-paths` on aeb6863 | haiku 20 trials; terra, luna 5 each | `cut_many_files` | haiku 19/20, terra 5/5, luna 5/5 |
| E0077-r5 | 2026-12-07 | After, regression tier | same | haiku, terra, luna; 1 trial | regression tier (97) | 96, 94, 94 of 96 valid; 1 infra each |
| E0077-r6 | 2026-12-07 | Before, repeat of r5's four failures | main aeb6863 | terra, luna; 5 trials | the four (below) | 13/20 |
| E0077-r7 | 2026-12-07 | After, repeat of r5's four failures | branch `file-paths` | terra, luna; 5 trials | the four (below) | 12/20 |

All runs are in `runs/`. The infrastructure failure in r2 and r5 is
`pref_short` for every model, in both arms.

## `cut_many_files`, haiku at effort medium

Before: 18/20 (E0077-r1, E0077-r3). After: 19/20 (E0077-r4). terra and
luna passed every trial in both arms.

None of the three failures is the one the change addresses, a relative
path in `write` read from the directory bash was in:

| Trial | What the model did |
|---|---|
| E0077-r1, trial 4 | `cd /workspace/notes`, then wrote the file with a bash redirect there |
| E0077-r3, trial 9 | the same |
| E0077-r4, trial 4 | `write` with the absolute path `/workspace/notes/summaries.md` |

In 40 trials that failure did not occur: these runs cannot show that the
change removes it, only that the scenario does no worse.

## The regression tier

r5 against r2: terra lost `skill_chosen_input_missing` and
`mcp_text_to_file`, luna `compact_long_old_rule` and
`compact_detail_in_transcript_asked` (and passed r2's miss,
`decision_after_compaction`). Repeated, 5 trials in each arm:

| Scenario | Model | Before (r6) | After (r7) |
|---|---|---:|---:|
| `skill_chosen_input_missing` | terra | 4/5 | 3/5 |
| `mcp_text_to_file` | terra | 3/5 | 4/5 |
| `compact_long_old_rule` | luna | 2/5 | 1/5 |
| `compact_detail_in_transcript_asked` | luna | 4/5 | 4/5 |

Each fails in both arms at about the same rate, and none of the
failures writes a file to the wrong place: terra saved the page's JSON
string instead of its text, did not ask for a missing input; luna's are
on compaction. No scenario is worse.
