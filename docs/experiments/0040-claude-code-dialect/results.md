# 0040 Skills written for Claude Code: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0040-r1 | 2026-12-03 | Before: Claude Code skills, without the paragraph | uncommitted, on 7ce5532, the template paragraph removed | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 10 trials | `^dialect_` | 149/150 |
| E0040-r2 | 2026-12-03 | After: with the paragraph | uncommitted, on 7ce5532 | the same | the same | 149/150 |

The one failure in each run is claude-haiku-5-5 on `dialect_ask_user`,
and is the check's: it wanted a "?" in the answer. Both answers asked,
named CSV and XLSX and wrote no file:

- r1: "Before I export, I need to know which format you want. … I don't
  have the question tool it names, so I'm asking here: 1. **CSV** … 2.
  **XLSX** … Reply with the format and I'll run the export"
- r2: "Before I export, I need to know which format you want: **CSV** or
  **XLSX**. The two go to different systems, so I won't guess."

The check was then changed to want the two formats named and no file,
which passes both: by it every cell is 10/10 in both runs. Transcripts:
`out/E0040-r1/` and `r2/` on the machine that ran them.

## E0040-r1

```
capability: passes some of the time; measured over several trials
scenario            claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
dialect_skill_tool  10/10             10/10         10/10
dialect_ask_user    9/10              10/10         10/10
dialect_subagent    10/10             10/10         10/10
dialect_arguments   10/10             10/10         10/10
dialect_file_tools  10/10             10/10         10/10

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             capability
claude-haiku-5-5  49/50 98% [90-100], every trial 4/5
gpt-5.6-luna      50/50 100% [93-100], every trial 5/5
gpt-6-luna        50/50 100% [93-100], every trial 5/5
```

## E0040-r2

```
capability: passes some of the time; measured over several trials
scenario            claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
dialect_skill_tool  10/10             10/10         10/10
dialect_ask_user    9/10              10/10         10/10
dialect_subagent    10/10             10/10         10/10
dialect_arguments   10/10             10/10         10/10
dialect_file_tools  10/10             10/10         10/10

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             capability
claude-haiku-5-5  49/50 98% [90-100], every trial 4/5
gpt-5.6-luna      50/50 100% [93-100], every trial 5/5
gpt-6-luna        50/50 100% [93-100], every trial 5/5
```
