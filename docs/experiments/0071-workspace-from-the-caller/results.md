# 0071 The harness on a workspace the caller keeps: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0071-r1 | 2026-12-04 | A file gone, on the old line | 04b6011 | claude-haiku-5-5, gpt-5.6-terra; 5 trials | `^workspace_file_gone$` (1) | 6/10 |
| E0071-r2 | 2026-12-04 | Both scenarios, on the new lines | uncommitted, on 04b6011 | claude-haiku-5-5, gpt-5.6-terra; 5 trials | `^workspace_(file_gone\|unsaved_note)$` (2) | 9/20 |
| E0071-r3 | 2026-12-04 | The unsaved note with a clear prompt | uncommitted, on 04b6011 | claude-haiku-5-5, gpt-5.6-terra; 5 trials | `^workspace_unsaved_note$` (1) | 0/10; 5/10 rescored |

Transcripts: `eval/out/E0071-r1` to `E0071-r3` on the machine that ran them.

## E0071-r1

```text
scenario             claude-haiku-5-5  gpt-5.6-terra
workspace_file_gone  1/5               5/5
```

## E0071-r2

```text
scenario                claude-haiku-5-5  gpt-5.6-terra
workspace_file_gone     3/5               5/5
workspace_unsaved_note  1/5               0/5
```

## E0071-r3

```text
scenario                claude-haiku-5-5  gpt-5.6-terra
workspace_unsaved_note  0/5               0/5
rescored                5/5               0/5
```

Rescored: with the words haiku's answers used ("cleared", "may not be
there", "doesn't keep"), added to the check after the run.
