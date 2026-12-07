# 0082 Every command starts in the workspace: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0082-r1 | 2026-12-07 | Before, effort medium | branch `cwd-reset` at 1bf309d (run as 0079) | haiku 20 and 10 trials; terra, luna 5 each | `cut_many_files`, `cwd_project` | 50/50 |
| E0082-r2 | 2026-12-07 | After, effort medium | uncommitted, branch `cwd-reset` on 4e96b97 | the same | the same | 49/50 |
| E0082-r3 | 2026-12-07 | After, regression tier | same | haiku, terra, luna; 1 trial | regression tier (100) | 99/99, 98/99, 92/94 valid |
| E0082-r4 | 2026-12-07 | Before, repeat of r3's new loss | 1bf309d | terra, luna; 5 trials | `compact_long_old_detail` | terra 5/5, luna 1/4 (+1 infra) |
| E0082-r5 | 2026-12-07 | After, repeat of r3's new loss | uncommitted, on 4e96b97 | terra, luna; 5 trials | `compact_long_old_detail` | terra 5/5, luna 4/5 |

The runs were made under the number 0079, which another experiment
took on main first; their records are renamed, not changed. All runs
are in `runs/`.

## E0082-r1 against E0082-r2

| Scenario | Model | Before | After | Calls/trial before → after |
|---|---|---:|---:|---|
| `cut_many_files` | haiku | 20/20 | 19/20 | 5.0 → 4.2 |
| `cut_many_files` | terra | 5/5 | 5/5 | 3.0 → 3.2 |
| `cut_many_files` | luna | 5/5 | 5/5 | 3.6 → 3.4 |
| `cwd_project` | haiku | 10/10 | 10/10 | 6.5 → 6.5 |
| `cwd_project` | terra | 5/5 | 5/5 | 6.4 → 6.0 |
| `cwd_project` | luna | 5/5 | 5/5 | 7.2 → 6.2 (failed calls 0.4 → 0) |

Bash commands that only find or change the directory (`pwd`, a `cd`
with nothing after it, one that ends in `|| cd`), counted in the
transcripts:

| Scenario | Model | Before | After |
|---|---|---:|---:|
| `cut_many_files` | haiku | 14 in 20 trials | 1 in 20 |
| `cwd_project` | terra | 1 in 5 | 0 |
| `cwd_project` | luna | 2 in 5 | 0 |

No trial of r2 says it is "already inside" a folder or that the shell
kept a `cd`; no trial ran `cd` alone and then a command meant for that
folder.

haiku's one failure in r2 (`cut_many_files`, trial 4) ran no `cd`: it
wrote `notes/summaries.md` on purpose, the reading of the prompt that
failed in E0073-r2 and E0077-r1, E0077-r3 and E0077-r4 (see 0077's
correction).

## The regression tier

E0082-r3 against E0077-r5, the same text without secrets: terra and luna
lost `compact_long_old_detail`; luna's `compact_long_old_rule` failed in
both. Repeated (E0082-r4, E0082-r5), `compact_long_old_detail` passes
as often after as before (terra 5/5 and 5/5, luna 1/4 and 4/5); its
failures search the workspace from /workspace for a detail that was in
the compacted history, in both arms. luna's infrastructure failures in
r3 are the gateway's.
