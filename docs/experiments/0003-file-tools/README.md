# 0003 File tools beside bash
Status: accepted

## Why
den is shell-first, so one option is bash alone: models edit files with
`sed`, `perl`, Python and heredocs, as a person would. The other is bash
plus `write` (a whole file) and `edit` (an exact replacement), as most
harnesses do (Claude Code, pi, crush, opencode). The question was whether
the file tools earn their place, or whether the mature Unix tools are
enough.

## Change
`runtime.Config.Tools` picks the sandbox tools a turn offers: bash alone, or
bash with write and edit (the default). The harness section's first line
names the tools offered. The eval runs each edit scenario in both arms,
`<scenario>:bash` and `<scenario>:edit`, and checks the files the turn left
behind, not what the model says.

## Example
The fix, the first line of `<harness>`, which now names the tools the
turn offers. With bash alone:

```diff
- You work in a Linux sandbox through three tools: bash, write and edit.
+ You work in a Linux sandbox through one tool: bash.
```

With the default it reads `… through 3 tools: bash, write and edit.`,
and the turn offers edit as it was then, one replacement per call:

```text
edit {path, old_text, new_text}
Replace one piece of text in a file. old_text must match the file exactly and occur once; include enough of the lines around it to make it unique.
```

The transcripts of E0003-r1 are not kept. Its results describe the bash
arm's miss in `edit_rename_across_files:bash` (gpt-5.6-terra, run 3): a
Python `str.replace('get_user', ...)` also renamed `get_user_count`,
`py_compile` passed, and the answer said the rename was done. With edit,
a replacement that does not match fails the call with
`old_text not found in <path>`, so the model knows.

## Risks
Two more tools in every request. Models might use edit where a shell
command is better, such as a rename across many files.

## Results
Runs: E0003-r1, in results.md. One A/B on five edit scenarios, two models.

## Decision
Accepted. With bash alone, both misses were wrong files the model reported
as done (E0003-r1): an escaping layer lost in a Python heredoc, and a rename
by substring. A failed edit call says so instead. Models did not use `sed`
much: with bash alone they mostly wrote Python heredocs, which adds a
layer of escaping. With edit offered they still used bash for the rename.
The cost of edit was one call per change (E0003-r1, several places), which
0004 addresses. Three runs per cell show a direction, not a significant
difference.
