# 0077 File paths from the workspace
Status: accepted

## Why

`write`, `edit` and `view` read a relative path from bash's current
directory, which the model's own `cd` changes and keeps between calls.
A user's relative path names a file from the workspace's root. With
reasoning on, claude-haiku-5-5 changes into a folder to read its files,
then writes the file the user asked for into that folder: the
regression scenario `cut_many_files` fails with "no summaries.md" at
effort medium in about half its trials, and the model says the file
ended up beside the notes because its shell was still there. Without
effort it passed every trial of the suite runs.

Neither harness the models were trained on works this way: Claude
Code's file tools take absolute paths, and Codex's shell commands and
patches run from the session's fixed directory.

## Change

`write`, `edit` and `view` read a relative path from /workspace, the
directory every turn starts in, whatever directory bash is in. Their
schemas say so ("absolute or relative to /workspace"). bash's own state
(its directory between calls) does not change.

## Risks

A model that changes into a project's folder and writes a relative path
meaning that folder now writes at the root. The regression tier covers
edits in folders (the edit scenarios, the skill and plugin scenarios).

## Plan, written before the runs

- E0077-r1: before, `cut_many_files` at effort medium: haiku 10 trials,
  terra and luna 5 each.
- E0077-r2: before, the regression tier, no effort, haiku, terra and
  luna, 1 trial.
- E0077-r3 and E0077-r4: the same two after the change.

Amended after E0077-r1 and E0077-r2, before any run of the change:
haiku passed 9/10 in E0077-r1, against about half in the runs that
prompted this (7/12 over the runs of 2026-12-06 and 2026-12-07), so ten
trials cannot show the change. E0077-r3 adds ten baseline trials of
haiku, and the change's arm runs twenty (E0077-r4); E0077-r5 is the
regression tier after. Accept if haiku after passes more often than the
twenty baseline trials (r1 and r3) with no model doing worse on it, and
the regression tier loses no scenario that a repeat shows is worse.

Before the amendment: accept if haiku's `cut_many_files` at effort medium passes at least
9/10, no model does worse on it, and the regression tier loses no
scenario that a repeat (5 trials, both arms) shows is worse. Reject
otherwise.

## Results

See [results.md](results.md). `cut_many_files` for haiku at effort
medium: 18/20 before (E0077-r1, E0077-r3), 19/20 after (E0077-r4); terra
and luna 5/5 in both. None of the three failures was a relative `write`
path read from bash's directory: two wrote the file with a bash redirect
after `cd notes`, one gave `write` the absolute path into `notes/`. The
regression tier (E0077-r2, E0077-r5) lost four scenarios on terra and
luna; repeated (E0077-r6, E0077-r7) each fails as often before as after
(13/20 against 12/20), and none for a file's place.

## Decision

Accepted by the amended rule (haiku 19/20 against 18/20, no model worse,
no scenario a repeat shows worse), as a change that does no harm, not
one these runs show helps: the failure it removes did not occur in 40
trials. It is kept because a relative path the user gives names a file
from the workspace's root, and the harnesses models are trained on read
it that way. The failure that remains in `cut_many_files` (the model
puts the file beside the notes it read, by a redirect or an absolute
path) is the model's choice, and no rule of den's reaches it.

## Correction (after the decision)

The Why above is wrong about the cause. The failing trial that prompted
this experiment (E0073-r2, haiku) gave `write` the absolute path
`/workspace/notes/summaries.md`, after saying "The shell kept the `cd`
from my last command, so I'm already inside `notes/`": the model chose
to put the file beside the notes, and no relative path was read from
bash's directory. All four failing trials (that one, E0077-r1 trial 4,
E0077-r3 trial 9, E0077-r4 trial 4) put it there on purpose, by an
absolute path or a bash redirect after `cd`; no trial of E0077-r1 to
E0077-r4 gave `write` a relative path after a `cd`. The change stays as
decided, for the reason the decision gives, and it removes no failure
these runs saw. What the failures share is bash's directory kept
between calls, which experiment 0082 tests.
