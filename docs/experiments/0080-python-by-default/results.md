# 0080 Tools called from Python by default: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0080-r1 | 2026-12-07 | bash | uncommitted, branch `codemode-python` on c2cfde6 | haiku, terra, luna; 5 trials | `^calls_` (7) | 93/105 |
| E0080-r2 | 2026-12-07 | python | uncommitted, branch `codemode-python` on c2cfde6 | haiku, terra, luna; 5 trials | `^calls_` (7) | 90/105 |
| E0080-r3 | 2026-12-07 | python-check | uncommitted, branch `codemode-python` on c2cfde6 | haiku, terra, luna; 5 trials | `^calls_` (7) | 84/98; 7 infra |
| E0080-r4 | 2026-12-07 | bash | uncommitted, branch `codemode-python` on c2cfde6 | haiku, terra, luna; 3 trials | the regression set (10) | 89/90 |
| E0080-r5 | 2026-12-07 | python | uncommitted, branch `codemode-python` on c2cfde6 | haiku, terra, luna; 3 trials | the regression set (10) | 90/90 |
| E0080-r6 | 2026-12-07 | python-check | uncommitted, branch `codemode-python` on c2cfde6 | haiku, terra, luna; 3 trials | the regression set (10) | 90/90 |
| E0080-r7 | 2026-12-07 | bash | uncommitted, branch `codemode-python` on c2cfde6 | haiku, terra, luna; 1 trial | regression tier (96) | 284/288; 3 infra |
| E0080-r8 | 2026-12-07 | python | uncommitted, branch `codemode-python` on c2cfde6 | haiku, terra, luna; 1 trial | regression tier (96) | 283/287; 4 infra |

All runs ran one at a time, on main's harness. r8 is python, the arm
the script picked from r2/r3 and r5/r6 (see the README on how).
