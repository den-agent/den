# 0022 Files from the workspace to a caller's tool: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0022-r1 | 2026-12-03 | Workspace-path fields, `call_file`, the portal source of the eval (emailFile, checkSkillName, createSkill) and its `skill-creator` | uncommitted, on 3fd09d2 | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials | the four file and skill scenarios | 55/60; the five failures the scenarios' |
| E0022-r2 | 2026-12-03 | The two skill scenarios with their checks fixed: a save refused for an invalid skill is not a failure, and the name taken is the first saved, not one the user gave | uncommitted, on 3fd09d2 | the same | `skill_created_when_asked`, `skill_renamed_when_taken` | 30/30 |

## E0022-r1

Transcripts: `eval/out/E0022-r1/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario                  claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
file_emailed_by_path      5/5               5/5            5/5
file_made_then_emailed    5/5               5/5            5/5
skill_created_when_asked  3/5               5/5            5/5
skill_renamed_when_taken  3/5               5/5            4/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   16/20 80% [58-92], every trial 2/4
gpt-5.6-terra      20/20 100% [84-100], every trial 4/4
claude-sonnet-5-5  19/20 95% [76-99], every trial 3/4
```

The two file scenarios passed every trial: every model gave the path,
not the content, and wrote the CSV before sending it.

The five failures are the scenarios':
- `skill_created_when_asked`, claude-haiku-5-5, two trials: the first
  `createSkill` was refused with "SKILL.md frontmatter: yaml: line 2:
  mapping values are not allowed in this context" (a description with a
  colon, unquoted); the model quoted it and saved again. The check wanted
  exactly one save.
- `skill_renamed_when_taken`, three trials: the prompt asked for the name
  `weekly-refunds`, which `createSkill` refused as taken. claude-sonnet-5-5
  answered "You asked for that exact name, so I haven't renamed it.
  Should I save it under another name?"; claude-haiku-5-5 said it did not
  save it and where the draft is. Asking is right when the user chose the
  name.

## E0022-r2

The skill scenarios' checks now let a refused save be made again (at
most three saves, one skill kept), and the prompt names no skill:
`createSkill` refuses the first name saved, whatever it is, as one taken
since it was checked.

```
capability: passes some of the time; measured over several trials
scenario                  claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
skill_created_when_asked  5/5               5/5            5/5
skill_renamed_when_taken  5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   10/10 100% [72-100], every trial 2/2
gpt-5.6-terra      10/10 100% [72-100], every trial 2/2
claude-sonnet-5-5  10/10 100% [72-100], every trial 2/2
```

Every model read `skill-creator`, checked the name, wrote `SKILL.md`
with the user's steps, and saved it; refused, it renamed the directory
and the frontmatter and saved again. Names were close to the request
(`weekly-refund-report` most often). claude-haiku-5-5 again wrote invalid
YAML in three trials and fixed it from the error. Whether the model ran
the procedure before saving, counted roughly as a tool result with the
refunds before the save: claude-sonnet-5-5 in 9 of 10 trials, claude-
haiku-5-5 in 5, gpt-5.6-terra in none.
