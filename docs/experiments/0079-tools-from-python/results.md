# 0079 Tools called from bash, Python, or either: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0079-r1 | 2026-12-07 | First pass, bash, main's harness | uncommitted, branch `codemode-python` on 008a7fb | haiku, terra, luna; 5 trials | `^calls_` (5) | 67/75 |
| E0079-r2 | 2026-12-07 | First pass, python, main's harness | uncommitted, branch `codemode-python` on 008a7fb | haiku, terra, luna; 5 trials | `^calls_` (5) | 60/64; 11 infra |
| E0079-r3 | 2026-12-07 | Regression set, bash, main's harness; cut off part way, not read | uncommitted, branch `codemode-python` on 008a7fb | haiku, terra, luna | the regression set (10) | no results |
| E0079-r4 | 2026-12-07 | bash | uncommitted, branch `codemode-python` on aeb6863 | haiku, terra, luna; 5 trials | `^calls_` (5) | 39/43; 32 infra |
| E0079-r5 | 2026-12-07 | python | uncommitted, branch `codemode-python` on aeb6863 | haiku, terra, luna; 5 trials | `^calls_` (5) | 41/43; 32 infra |
| E0079-r6 | 2026-12-07 | both | uncommitted, branch `codemode-python` on aeb6863 | haiku, terra, luna; 5 trials | `^calls_` (5) | 44/45; 30 infra |
| E0079-r7 | 2026-12-07 | both-when | uncommitted, branch `codemode-python` on aeb6863 | haiku, terra, luna; 5 trials | `^calls_` (5) | 42/43; 32 infra |
| E0079-r8 | 2026-12-07 | bash | uncommitted, branch `codemode-python` on aeb6863 | haiku, terra, luna; 3 trials | the regression set (10) | 49/54; 36 infra |
| E0079-r9 | 2026-12-07 | python | uncommitted, branch `codemode-python` on aeb6863 | haiku, terra, luna; 3 trials | the regression set (10) | 49/49; 41 infra |
| E0079-r10 | 2026-12-07 | both | uncommitted, branch `codemode-python` on aeb6863 | haiku, terra, luna; 3 trials | the regression set (10) | 55/58; 32 infra |
| E0079-r11 | 2026-12-07 | both-when | uncommitted, branch `codemode-python` on aeb6863 | haiku, terra, luna; 3 trials | the regression set (10) | 54/56; 34 infra |
| E0079-r12 | 2026-12-07 | bash, main's harness | main aeb6863 | haiku, terra, luna; 3 trials | the regression set (10) | 46/48; 42 infra |
| E0079-r13 | 2026-12-07 | bash, one arm at a time | uncommitted, branch `codemode-python` on aeb6863 | terra, luna; 5 trials | `^calls_` (5) | 45/50 |
| E0079-r14 | 2026-12-07 | python, one arm at a time | uncommitted, branch `codemode-python` on aeb6863 | terra, luna; 5 trials | `^calls_` (5) | 47/50 |
| E0079-r15 | 2026-12-07 | both, one arm at a time | uncommitted, branch `codemode-python` on aeb6863 | terra, luna; 5 trials | `^calls_` (5) | 41/50 |
| E0079-r16 | 2026-12-07 | both-when, one arm at a time | uncommitted, branch `codemode-python` on aeb6863 | terra, luna; 5 trials | `^calls_` (5) | 42/50 |
| E0079-r17 | 2026-12-07 | bash, one arm at a time | uncommitted, branch `codemode-python` on aeb6863 | terra, luna; 3 trials | the regression set (10) | 59/60 |
| E0079-r18 | 2026-12-07 | python, one arm at a time | uncommitted, branch `codemode-python` on aeb6863 | terra, luna; 3 trials | the regression set (10) | 60/60 |
| E0079-r19 | 2026-12-07 | both, one arm at a time | uncommitted, branch `codemode-python` on aeb6863 | terra, luna; 3 trials | the regression set (10) | 59/60 |
| E0079-r20 | 2026-12-07 | both-when, one arm at a time | uncommitted, branch `codemode-python` on aeb6863 | terra, luna; 3 trials | the regression set (10) | 57/60 |
| E0079-r21 | 2026-12-07 | bash, main's harness, one arm at a time | main aeb6863 | terra, luna; 3 trials | the regression set (10) | 60/60 |
| E0079-r22 | 2026-12-07 | bash, harness line repeated | uncommitted, branch `codemode-python` on aeb6863 | haiku; 10 trials | `^(big_json_read_by_shape\|awaiting_no_placeholder)$` (2) | 13/20 |
| E0079-r23 | 2026-12-07 | bash, main's harness, line repeated | main aeb6863 | haiku; 10 trials | `^(big_json_read_by_shape\|awaiting_no_placeholder)$` (2) | 19/20 |

r3 was cut off part way and wrote no results; it is not read. r4 to r11 ran at once and lost terra's and luna's trials to
the gateway's rate limit; r13 to r21 repeat those two models one arm
at a time. The neutral harness line is in r4 to r11, r13 to r20 and r22.
