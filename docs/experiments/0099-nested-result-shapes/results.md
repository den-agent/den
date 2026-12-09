# 0099 Nested result shapes: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0099-r1 | 2026-12-10 | Arm A, top-level shapes | uncommitted, on 28e755b | sonnet, haiku; 5 trials | `result_fields_nested` | 9/10 |
| E0099-r2 | 2026-12-10 | Arm B, nested shapes | uncommitted, on 28e755b | sonnet, haiku; 5 trials | `result_fields_nested` | 10/10 |
| E0099-r3 | 2026-12-10 | Regression tier at arm B, before the catalogue budget | uncommitted, on 28e755b | sonnet, haiku; 1 trial | regression | 276/276 |
| E0099-r4 | 2026-12-10 | The catalogue scenarios with the budget, while a nullable field still showed `{}` at the top level | uncommitted, on 28e755b | sonnet, haiku; 1 trial | `catalog_*`, regression | 23/24 |
| E0099-r5 | 2026-12-10 | r4's miss, before the change | 28e755b | haiku; 5 trials | `catalog_unnamed_security` | 5/5 |
| E0099-r6 | 2026-12-10 | r4's miss, at r4's code | uncommitted, on 28e755b | haiku; 5 trials | `catalog_unnamed_security` | 4/5 |

The runs are in `runs/`.

## E0099-r1 and r2

```
arm  model              pass  calls  input tokens  first command
A    claude-sonnet-5-5  5/5   3.2    19.8K         prints the result whole, 5/5
A    claude-haiku-5-5   4/5   3.8    20.9K         prints the result whole, 5/5
B    claude-sonnet-5-5  5/5   3.2    19.6K         filters by the nested fields, 5/5
B    claude-haiku-5-5   5/5   2.8    16.4K         filters by the nested fields, 5/5
```

No command in either arm named a field the result does not have. In arm
A every trial printed the result first (`| jq '.'` or nothing), read the
field names from the saved output's start, and filtered the saved file
after; in arm B every trial filtered on its first command with
`.document.code` and `.passages[0].locator`. Arm A's miss filtered the
hits by `.document.code == "POL-RET-02"`, which is null on the
document's later hits, never saw the clause, and said it could not find
it.

## E0099-r3

```
E0098-r1 -> E0099-r3, cells both ran (a scenario on a model)
scenario  model  before  after

0 cells up, 0 down, 276 the same; sign test p = 1.000 (two-sided)
```

r3 ran before the catalogue budget, so its large catalogue scenarios had
the grown lines; their cells are replaced by the final code's below.

## The catalogue scenarios

r4 ran them with the budget: 23/24, `catalog_unnamed_security` failed on
haiku (it searched GitHub for the project, not Supabase). Its prompt
differed from main's only by `{}` or `[]` after a field that may be null
(`repository{}` where main has `repository`). r5 and r6 repeated the
cell: 5/5 before, 4/5 at r4's code, the same miss.

The final code shows a field's top-level shape as main does, so every
tool list past the budget at two levels has main's lines byte for byte:
all 261 lines of the five catalogue fixtures, checked with
`source.LineTo(t, 1)` against main's `source.Line`. Each fixture with
result schemas (GitHub 20.1KB, Sentry 22.7KB at two levels) is past the
budget alone, so every catalogue scenario's prompt is main's, and its
cells are E0098-r1's. The other regression scenarios' prompts are the
same as at r3: none of their result schemas has alternatives.

## Cost

Lines the tool list grows by, at the final code:

```
tool list                          before   after
the caller's knowledge search      59       305   (the shape alone)
the caller's knowledge read        120      200   (the shape alone)
the eval's shop source (3 tools)   301      301   (no nested result fields)
GitHub fixture (96 tools)          13,842   13,842  (past the budget at 2 levels)
Sentry fixture (79 tools)          13,694   13,694  (the same)
```
