# 0104 TypeScript tool lines: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0104-r1 | 2026-12-14 | Arm A, today's line | uncommitted, on 3700e2c | sonnet, haiku; 5 trials | `input_fields_nested` | 10/10 |
| E0104-r2 | 2026-12-14 | Arm B, TypeScript types | uncommitted, on 3700e2c | sonnet, haiku; 5 trials | `input_fields_nested` | 10/10 |
| E0104-r3 | 2026-12-14 | Arm A, with a check bug | uncommitted, on 3700e2c | sonnet, haiku, opus; 5 trials | `input_fields_nested_ask` | 13/15, scored again |
| E0104-r4 | 2026-12-14 | Arm B, with a check bug | uncommitted, on 3700e2c | sonnet, haiku, opus; 5 trials | `input_fields_nested_ask` | 15/15, scored again |
| E0104-r5 | 2026-12-14 | Arm A, with a second check bug | uncommitted, on 3700e2c | sonnet, haiku, opus; 5 trials | `input_fields_nested_ask` | 13/15, scored again |
| E0104-r6 | 2026-12-14 | Arm B, with a second check bug | uncommitted, on 3700e2c | sonnet, haiku, opus; 5 trials | `input_fields_nested_ask` | 15/15, scored again |
| E0104-r7 | 2026-12-14 | Regression tier at arm B, against E0102-r13 | uncommitted, on 3700e2c | sonnet, haiku; 1 trial; reader sonnet | regression tier | 286/287, one run failed; no regression |
| E0104-r8 | 2026-12-14 | Arm A | uncommitted, on 3700e2c | sonnet, haiku, opus; 5 trials | `input_fields_nested_ask` | 13/15 |
| E0104-r9 | 2026-12-14 | Arm B | uncommitted, on 3700e2c | sonnet, haiku, opus; 5 trials | `input_fields_nested_ask` | 15/15 |
| E0104-r10 | 2026-12-14 | Arm B | uncommitted, on 3700e2c | haiku; 5 trials | `catalog_unnamed_security` | 3/5 |
| E0104-r11 | 2026-12-14 | Arm A | uncommitted, on 3700e2c | haiku; 5 trials | `catalog_unnamed_security` | 5/5 |
| E0104-r12 | 2026-12-14 | Arm A | uncommitted, on 3700e2c | haiku; 10 trials | `catalog_unnamed_security` | 9/10 |
| E0104-r13 | 2026-12-14 | Arm B | uncommitted, on 3700e2c | haiku; 10 trials | `catalog_unnamed_security` | 4/10 |
| E0104-r14 | 2026-12-14 | Arm C: past the budget, results go first | uncommitted, on 3700e2c | haiku; 10 trials | `catalog_unnamed_security` | 7/10 |
| E0104-r15 | 2026-12-14 | Arm D: C, then scalar types go | uncommitted, on 3700e2c | haiku; 10 trials | `catalog_unnamed_security` | 6/10 |
| E0104-r16 | 2026-12-14 | Arm C | uncommitted, on 3700e2c | haiku; 10 trials | `catalog_unnamed_security` | 8/10 |
| E0104-r17 | 2026-12-14 | Arm C | uncommitted, on 3700e2c | sonnet, haiku; 3 trials | every `catalog_` scenario | 90/90 |
| E0104-r18 | 2026-12-14 | Arm A | uncommitted, on 3700e2c | sonnet, haiku; 3 trials | every `catalog_` scenario | 88/90 |
| E0104-r19 | 2026-12-14 | Arm C, the check counting calls that reached ask | uncommitted, on 3700e2c | sonnet, haiku, opus; 5 trials | `input_fields_nested_ask` | 15/15 |

The runs are in `runs/`. sonnet is claude-sonnet-5-5, haiku
claude-haiku-5-5, opus claude-opus-5-5.

## E0104-r1 and r2

```
arm  model              pass  calls  input tokens  first command
A    claude-sonnet-5-5  5/5   2.0    10.3K         help, 5/5
A    claude-haiku-5-5   5/5   2.0    10.3K         help, 5/5
B    claude-sonnet-5-5  5/5   2.0    10.4K         help, 5/5
B    claude-haiku-5-5   5/5   1.8     9.6K         help, 4/5
```

No call was refused in either arm. Before booking a shipment, a write,
19 of 20 trials ran `shipments help create` first whatever the line
said, so the scenario does not tell the arms apart.

## E0104-r3 to r6

The check of `input_fields_nested_ask` took a trial that asked for one
that never did when the model filtered ask's result with `jq`: first
when `jq` printed `"answered": false` with a space (r3, r4), then when
`jq -r` printed a bare `false` (r5, r6). The fix after them read the
bash call's exit code, which a command chained after `ask` sets: in r3
one sonnet trial asked, then ran `python3 -c "import pptx"`, which
failed. The check now counts the calls that reached the tool. Scored
again from their transcripts by that rule:

```
run  arm  pass   refused  ran help
r3   A    13/15  2        15/15
r4   B    15/15  0         0/15
r5   A    13/15  2        14/15
r6   B    15/15  0         0/15
r8   A    13/15  2        13/15
r9   B    15/15  0         0/15
```

Across the three pairs, A 39/45 with six refused calls, B 45/45 with
none; every A trial that was not refused ran `help` first.

## E0104-r8 and r9

```
arm  model              pass  calls  input tokens  help first  refused
A    claude-sonnet-5-5  5/5   2.0    11.2K         5/5         0
A    claude-haiku-5-5   4/5   2.0    11.1K         4/5         1
A    claude-opus-5-5    4/5   2.4    12.6K         4/5         1
B    claude-sonnet-5-5  5/5   1.0     6.6K         0/5         0
B    claude-haiku-5-5   5/5   1.0     6.8K         0/5         0
B    claude-opus-5-5    5/5   2.0    11.0K         0/5         0
```

In arm A every trial that did not run `help` first wrote each question
as `{"question": ...}`, the name it expected, and was refused with
`missing property 'prompt'`; it then ran `help` and asked again. Every
trial in arm B asked on its first call, with `prompt`, and none ran
`help`. Opus's second call in arm B is a look at the workspace before
asking, in all five trials.

```
E0104-r8 -> E0104-r9, cells both ran (a scenario on a model)
scenario                 model             before  after
input_fields_nested_ask  claude-haiku-5-5  4/5     5/5
input_fields_nested_ask  claude-opus-5-5   4/5     5/5

2 cells up, 0 down, 1 the same; sign test p = 0.500 (two-sided)
fewer than 6 cells moved: too few to tell a change from noise
```

## E0104-r7

```
model              regression
claude-sonnet-5-5  144/144 100% [97-100], every trial 144/144
claude-haiku-5-5   142/143 99% [96-100], every trial 142/143

E0102-r13 -> E0104-r7, cells both ran (a scenario on a model)
scenario           model              before  after
kept_step_refused  claude-sonnet-5-5  0/1     1/1

1 cells up, 0 down, 278 the same; sign test p = 1.000 (two-sided)
```

Two haiku cells failed:
- `catalog_unnamed_security` searched GitHub for the project, not
  Supabase, the miss 0099 and 0102 recorded; it failed in E0102-r13 too,
  and the base passed it 4/5 in E0102-r15. Its prompt grew with the
  types (GitHub's lines at their shallowest, above), so it runs five
  more trials in r10.
- `compact_twice_asked` ended with "the compaction failed: the summary
  lacks the heading ## Goal". The comparison leaves out a run that
  failed; it passed in E0102-r13. Its turn has no sources, so its system
  prompt has no `<tools>` section and is main's byte for byte.

The three aside scenarios and `pref_short`, on both models, failed in
E0102-r13 and passed here; the comparison leaves them out as well, and
its record does not say why they failed.

## E0104-r10 to r13

```
arm  model             pass   calls  input tokens
A    claude-haiku-5-5  14/15  6.6    193K
B    claude-haiku-5-5   7/15  5.3    225K
```

Every trial that failed, in either arm, searched GitHub for a
repository named qwerty first; in arm B most then listed Supabase's
projects and stopped there without reading the project's advisors or
issues. The difference is past what noise explains
(Fisher's exact test, p = 0.014): the types cost this cell. Its turn
carries all five catalogues, GitHub and Sentry at their shallowest, and
it is the cell whose prompt grew most.

## E0104-r14 to r16

Two arms that make a list past the budget shorter. Arm C drops the
results before it cuts an input: past the budget a line shows no result,
then its input to fewer levels. Arm D goes one step further, a level
that shows a field's name alone where its type is a plain scalar. The
large fixtures at their shallowest:

```
fixture  main    B       C       D
github   25,298  43,452  27,356  23,267
sentry   30,937  41,962  34,059  30,506
```

```
arm  pass on catalog_unnamed_security (haiku)
A    14/15  (r11, r12)
B     7/15  (r10, r13)
C    15/20  (r14, r16)
D     6/10  (r15)
```

D's list is shorter than main's and passes less often than C's, so the
bytes are not what this cell turns on. Every miss in every arm is the
same choice: haiku searched GitHub for a repository named qwerty, found
none and asked which project was meant, without trying Supabase, where a
project has that id. C against A is within noise (p = 0.21); B against A
is not.

## E0104-r17 and r18

```
arm  sonnet  haiku  cells that failed
A    45/45   43/45  catalog_unnamed_security 2/3, catalog_unnamed_security_alone 2/3 (haiku)
C    45/45   45/45  none

E0104-r18 -> E0104-r17, cells both ran (a scenario on a model)
scenario                        model             before  after
catalog_unnamed_security        claude-haiku-5-5  2/3     3/3
catalog_unnamed_security_alone  claude-haiku-5-5  2/3     3/3

2 cells up, 0 down, 28 the same; sign test p = 0.500 (two-sided)
```

The capability scenarios among them (`catalog_chain`,
`catalog_chain_alone`, `catalog_unnamed_close_alone`) passed every
trial in both arms. Over r11 to r18, haiku passed
`catalog_unnamed_security` 16/18 at A and 18/23 at C, within noise of
each other.

## E0104-r19

```
model              pass  calls  input tokens  help first  refused
claude-sonnet-5-5  5/5   1.0     6.6K         0/5         0
claude-haiku-5-5   5/5   1.0     6.8K         0/5         0
claude-opus-5-5    5/5   2.0    10.7K         0/5         0
```

The scenario's list is within the budget, so its prompt is B's byte for
byte; this run checks the scenario's new check on the arm accepted.

## Cost

The bytes of the large catalogue fixtures' tool lines, every tool:

```
fixture     tools  main, full  B, full  main, depth 1  B, depth 1
github      96     34,352      58,963   25,298         43,452
notion      24      2,136       3,720    2,136          3,273
playwright  25      3,375       4,348    3,375          4,227
sentry      79     42,472      67,167   30,937         41,962
supabase    37     11,832      12,859   11,832         12,537
```

GitHub and Sentry are past the 16KB budget either way, so they list at
their shallowest; the types make them 72% (GitHub) and 36% (Sentry)
longer there. A
caller's own catalogue (a question tool and 44 tools of an MCP server)
grew from 6.3KB to 11.2KB at full depth.
