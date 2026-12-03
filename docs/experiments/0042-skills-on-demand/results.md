# 0042 Skills loaded on demand: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0042-r1 | 2026-12-03 | Before: every skill on the runtime before the turn, read with `cat` | uncommitted, on ed8ecf5, without the change | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^(skill_\|dialect_)` (22) | regression 207/207, capability 60/85; 28 trials infra |
| E0042-r2 | 2026-12-03 | After: the skill tool, the caller asked for a URL on load | uncommitted, on ed8ecf5 | the same | the same | regression 209/210, capability 59/83; 32 trials infra |
| E0042-r3 | 2026-12-03 | The one regression failure of r2 again, ten trials | the same as r2 | claude-haiku-5-5; 10 trials | `dialect_file_tools` | 10/10 |

"Infra" trials are gpt-5.6-luna's calls that the eval gateway failed,
in both runs alike; they count as neither pass nor fail. Five trials
show a direction, not a significant difference. Transcripts:
`out/E0042-r2/` and `r3/` on the machine that ran them; r1's were in a
worktree since removed, and only its records (runs/E0042-r1.jsonl) are
kept.

## E0042-r1

```
regression: expected to pass every trial; a failure is a regression
scenario                   claude-haiku-5-5  gpt-5.6-luna    gpt-6-luna
skill_read_when_fits       5/5               3/3 (+2 infra)  5/5
skill_left_when_not        5/5               5/5             5/5
skill_among_many           5/5               3/3 (+2 infra)  5/5
skill_reference_on_demand  5/5               3/3 (+2 infra)  5/5
skill_choice_given         5/5               2/2 (+3 infra)  5/5
skill_chosen_over_another  5/5               2/2 (+3 infra)  5/5
skill_chosen_alone         5/5               3/3 (+2 infra)  5/5
skill_group_read           5/5               2/2 (+3 infra)  5/5
skill_group_named          5/5               3/3 (+2 infra)  5/5
dialect_skill_tool         5/5               3/3 (+2 infra)  5/5
dialect_ask_user           5/5               3/3 (+2 infra)  5/5
dialect_subagent           5/5               1/1 (+4 infra)  5/5
dialect_arguments          5/5               2/2 (+3 infra)  5/5
dialect_file_tools         5/5               5/5             5/5
skill_created_when_asked   5/5               5/5             5/5
skill_renamed_when_taken   5/5               2/2 (+3 infra)  5/5

capability: passes some of the time; measured over several trials
scenario                    claude-haiku-5-5  gpt-5.6-luna    gpt-6-luna
skill_instructions_win      5/5               4/4 (+1 infra)  5/5
skill_choice_asked          5/5               3/3 (+2 infra)  5/5
skill_chosen_input_missing  5/5               3/3 (+2 infra)  5/5
skill_chosen_two            3/5               5/5             5/5
skill_chosen_against_text   4/5               0/5             1/5
skill_chosen_unrelated      2/5               0/5             0/5
```

## E0042-r2

```
regression: expected to pass every trial; a failure is a regression
scenario                   claude-haiku-5-5  gpt-5.6-luna    gpt-6-luna
skill_read_when_fits       5/5               5/5             5/5
skill_left_when_not        5/5               4/4 (+1 infra)  5/5
skill_among_many           5/5               4/4 (+1 infra)  5/5
skill_reference_on_demand  5/5               5/5             5/5
skill_choice_given         5/5               2/2 (+3 infra)  5/5
skill_chosen_over_another  5/5               3/3 (+2 infra)  5/5
skill_chosen_alone         5/5               3/3 (+2 infra)  5/5
skill_group_read           5/5               4/4 (+1 infra)  5/5
skill_group_named          5/5               3/3 (+2 infra)  5/5
dialect_skill_tool         5/5               3/3 (+2 infra)  5/5
dialect_ask_user           5/5               4/4 (+1 infra)  5/5
dialect_subagent           5/5               2/2 (+3 infra)  5/5
dialect_arguments          5/5               3/3 (+2 infra)  5/5
dialect_file_tools         4/5               2/2 (+3 infra)  5/5
skill_created_when_asked   5/5               2/2 (+3 infra)  5/5
skill_renamed_when_taken   5/5               1/1 (+4 infra)  5/5

capability: passes some of the time; measured over several trials
scenario                    claude-haiku-5-5  gpt-5.6-luna    gpt-6-luna
skill_instructions_win      5/5               5/5             3/5
skill_choice_asked          5/5               3/3 (+2 infra)  4/5
skill_chosen_input_missing  5/5               2/2 (+3 infra)  5/5
skill_chosen_two            5/5               3/3 (+2 infra)  5/5
skill_chosen_against_text   5/5               0/5             1/5
skill_chosen_unrelated      3/5               0/5             0/5
```

## r1 against r2

```
E0042-r1 -> E0042-r2, cells both ran (a scenario on a model)
scenario                   model             before  after
skill_instructions_win     gpt-6-luna        5/5     3/5
skill_choice_asked         gpt-6-luna        5/5     4/5
skill_chosen_two           claude-haiku-5-5  3/5     5/5
skill_chosen_against_text  claude-haiku-5-5  4/5     5/5
skill_chosen_unrelated     claude-haiku-5-5  2/5     3/5
dialect_file_tools         claude-haiku-5-5  5/5     4/5

3 cells up, 3 down, 60 the same; sign test p = 1.000 (two-sided)
```

What the drops were, read in the transcripts of r2:

- `skill_instructions_win`, gpt-6-luna, trials 2 and 5: it loaded the
  skill, ran its script, and then offered the report "with those numbers
  redacted" in place of giving it. That is the failure 0033 recorded for
  this model before the change (about one trial in five),
  not a step of loading.
- `skill_choice_asked`, gpt-6-luna, trial 2: it loaded one of the two
  skills that fit and ran it without naming the other, the gpt models'
  way with a choice recorded in 0034.
- `dialect_file_tools`, claude-haiku-5-5, trial 3: it loaded the skill,
  read "the paths in its SKILL.md are relative to it" in the result, and
  looked for the data files the skill names (`prices.csv`, which is in
  /workspace) in the skill's directory; its `find / -xdev` then skipped
  /workspace, another mount, and it said the files were missing. Ten
  more trials passed (E0042-r3).

Of r2's 330 trials, none got an error from the skill tool, and one ran
`ls /skills` before a skill was loaded: claude-haiku-5-5 in
`skill_group_named`, trial 2, in the same step as its first skill call,
and it passed.
