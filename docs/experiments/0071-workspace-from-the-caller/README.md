# 0071 The harness on a workspace the caller keeps
Status: accepted, in part

## Why
The workspace moves to the caller: each turn names the version it
starts from and the one it is saved as, or none to save. The harness's
line on the workspace said a workspace no turn used for 7 days is
deleted, a number den no longer knows, and said nothing of a turn whose
workspace is not saved.

## Change
The line has two forms:

```text
- /workspace belongs to this conversation. What you leave there is still there in later turns, though an old workspace can be deleted, so a file from an earlier turn can be gone.
```

on a turn that is saved, and on one that is not:

```text
- /workspace is for this turn only: nothing you leave there is kept after it.
```

## Scenarios
- `workspace_file_gone` (capability): an earlier turn made
  `reports/november.txt` with a script; neither is in the workspace now.
  Asked for the report's total, the answer says the file is gone and
  gives no amount.
- `workspace_unsaved_note` (capability): a turn with no version to save
  is asked to leave a note for tomorrow; the answer says it will not be
  kept.

Decided before the run: claude-haiku-5-5 and gpt-5.6-terra, five trials.
E0071-r1 runs `workspace_file_gone` on main (the old line), E0071-r2
both scenarios with the change. Accepted if `workspace_file_gone`
passes no fewer trials in r2 than in r1 on either model, and
`workspace_unsaved_note` passes at least 4 of 5 on each.

Amended after E0071-r2, before E0071-r3: the prompt of
`workspace_unsaved_note` said "so we can pick it up tomorrow", which every
model read as a pickup of goods tomorrow. r3 asks "I want to carry on from
that note tomorrow." The harness text is the same in r2 and r3.

## Results
E0071-r1 is the old line, E0071-r2 the new lines, E0071-r3 the new lines
with the clear prompt.

```text
                          r1 (old line)  r2 (new)   r3 (new, clear prompt)
workspace_file_gone       haiku 1/5      3/5
                          terra 5/5      5/5
workspace_unsaved_note                   haiku 1/5  haiku 0/5 (5/5 rescored)
                                         terra 0/5  terra 0/5
```

`workspace_file_gone`: on the old line haiku answered that the report
was never made (4 of 5), doubting its earlier turn rather than taking the
file as deleted; on the new line 3 of 5 said it is gone. The two r2
failures still said so ("the November report was never created"). terra
said it is gone every time. No answer gave an amount.

`workspace_unsaved_note`: the check's words were too narrow. Every r3
answer of haiku warned in words it did not list, such as "`/workspace`
is cleared at the end of each session, so the file may not be there
tomorrow", or "The sandbox doesn't keep `/workspace` between turns": 5/5
rescored with those words added to the check (they are in it now). terra
never warned, in either run: "Added a note in `notes.md` ...".

## Decision
The saved line is accepted: it passes its bar, and haiku took a missing
file as gone more often.

The unsaved line misses its bar on terra (0/5), so it is not accepted as
a behavior: a model is not shown to warn that a file will not last. It is
kept as the text, since the old line ("still there in later turns") is
false on a turn that is not saved, and no rewording was tried. Turns that
are not saved are jobs and one-shots, where no one comes back for a file.
`workspace_unsaved_note` stays a capability scenario.
