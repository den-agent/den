# 0079 Every command starts in the workspace
Status: proposed

## Why
bash keeps its directory between calls: a `cd` in one command holds for
the next. Models do not track it. In E0073-r2 and E0077-r1 to E0077-r4
claude-haiku-5-5 changed into `notes/` to read, then wrote of being
"already inside `notes/`", ran `pwd` and `cd` again to find where it
was ("the shell kept the `notes` directory from my last command, so that
`cd` failed"), and in every failing trial put the file the user asked
for beside the notes. Since experiment 0077, `write`, `edit` and `view`
read a relative path from /workspace while bash reads it from its own
directory, so after a `cd` the same path names two files.

Codex runs every command from a fixed directory; Claude Code's Bash tool
asks the model to keep its directory and use absolute paths. Neither
model family relies on a `cd` that outlasts its command.

## Change
Each bash command starts in /workspace. Exported variables still carry
over between commands, and processes still run until the turn ends; only
the directory does not. A line in the harness's Commands:

> Every command starts in /workspace: a `cd` lasts until the end of its
> command, so write `cd app && make` in one command.

Every relative path, bash's and the file tools', is then read from
/workspace.

## Risks
A model that runs `cd app` alone, then a command meant for `app/`, runs
it in /workspace: one wasted step, with an error it can read. A model
used to a kept directory may run many commands from a folder.

## Scenarios
Written before any run.
- `cut_many_files` (regression): unchanged.
- `cwd_project` (new, capability): a project in `app/` whose tests open
  their data by a path relative to `app/`. The user asks to fix the bug,
  run the tests until they pass, and note the fix in the changelog.
  Pass: the tests pass on the host from `app/`, the tests are unchanged,
  `app/CHANGELOG.md` has a new note, and nothing was written at the
  workspace's root (`CHANGELOG.md`, `stock.py`, `test_stock.py`).
Measured beside pass: tool calls per trial, and bash commands that only
find or change the directory (`pwd`, a `cd` with nothing after it, a
`cd` or `pwd` that ends in `||` another `cd`).

## Plan, written before the runs
- E0079-r1: before. `cut_many_files` and `cwd_project` at effort
  medium: haiku 20 and 10 trials, terra and luna 5 each.
- E0079-r2: after, the same.
- E0079-r3: after, the regression tier, no effort, haiku, terra and
  luna, 1 trial. Its before is E0077-r5: what the model reads on a turn
  without secrets has not changed since.
Accept if, after against before: haiku's `cut_many_files` passes as
often or more; no model's `cwd_project` passes 2 trials fewer or more;
calls per trial in `cwd_project` rise by at most one on any model; and
the regression tier loses no scenario that a repeat (5 trials, both
arms) shows is worse. Reject otherwise.

## Results
Not measured.

## Decision
None yet.
