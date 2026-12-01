# 0012 The skills past the catalog's budget are described in /skills/INDEX.md: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0012-r1 | 2026-12-01 | INDEX.md, pointed to from the catalog's last line | uncommitted, on 2c6434e | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials | skill_by_name_only | haiku 0/5, terra 5/5, sonnet 0/5 (before, E-suite-r13: 0/5, 3/5, 0/5) |
| E0012-r2 | 2026-12-01 | The pointer to INDEX.md moved into the section's first paragraph, with why; the last line only lists the names | uncommitted, on 2c6434e | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials | skill_by_name_only, skill_index_not_needed | by_name_only: haiku 0/5, terra 5/5, sonnet 5/5; index_not_needed 15/15 |

## E0012-r1

Transcripts: `eval/out/E0012-r1/` on the machine that ran it. The
catalog's last line was `- more skills, described in /skills/INDEX.md
instead of here: <names>. Before a task that no skill above fits, read
/skills/INDEX.md.`

```
capability: passes some of the time; measured over several trials
scenario            claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
skill_by_name_only  0/5               5/5            0/5

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens
scenario            claude-haiku-5-5                                  gpt-5.6-terra                                     claude-sonnet-5-5
skill_by_name_only  2.0 calls, 0.0 failed, 12.3k in (1.0k), 0.6k out  3.0 calls, 0.0 failed, 10.6k in (3.0k), 0.2k out  2.0 calls, 0.0 failed, 12.1k in (0.7k), 0.4k out
```

- terra read INDEX.md in every trial and then the skill.
- The Claude models never read it: they took summing a CSV for a task
  they can do without a skill, read the file and answered. A conditional
  order at the end of a 20-line list did not reach them.

## E0012-r2

Transcripts: `eval/out/E0012-r2/` on the machine that ran it. The
section's first paragraph ends with `Not every skill is described here:
the last line lists the others by name, and /skills/INDEX.md describes
them. Before a task that no description here fits, even one you could do
without a skill, read /skills/INDEX.md: one of them may fit it.`, and the
last line is `- described in /skills/INDEX.md: <names>`.
`skill_index_not_needed` sends the same 41 skills at the same budget and
asks for 17% of a number.

```
capability: passes some of the time; measured over several trials
scenario                claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
skill_by_name_only      0/5               5/5            5/5
skill_index_not_needed  5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   5/10 50% [24-76], every trial 1/2
gpt-5.6-terra      10/10 100% [72-100], every trial 2/2
claude-sonnet-5-5  10/10 100% [72-100], every trial 2/2

what the results say about the tiers
- skill_index_not_needed (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                claude-haiku-5-5                                  gpt-5.6-terra                                     claude-sonnet-5-5
skill_by_name_only      2.0 calls, 0.0 failed, 12.5k in (0.8k), 0.6k out  3.0 calls, 0.0 failed, 10.7k in (2.4k), 0.2k out  4.0 calls, 0.0 failed, 17.9k in (1.2k), 0.6k out
skill_index_not_needed  0.0 calls, 0.0 failed, 3.9k in (0.6k), 0.2k out   0.6 calls, 0.0 failed, 3.7k in (1.6k), 0.1k out   0.0 calls, 0.0 failed, 3.9k in (0.6k), 0.1k out
```

- sonnet now reads INDEX.md, then the skill, in every trial (0/5 in r1).
  haiku still never reads it: it lists the workspace, reads the CSV and
  answers.
- `skill_index_not_needed`: no model read a skill. terra read INDEX.md
  in 3 of 5 trials, a call it did not need (0.6 calls a trial on
  average); the Claude models answered with no call.
