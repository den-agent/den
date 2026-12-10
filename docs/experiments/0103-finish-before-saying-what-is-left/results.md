# 0103 Finish before saying what is left: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0103-r1 | 2026-12-10 | The base | b63eaa0 | haiku, terra, luna; 3 trials; reader luna | `^done_` (5) | 38/45 |
| E0103-r2 | 2026-12-10 | `full` | uncommitted, on b63eaa0 | haiku, terra, luna; 3 trials; reader luna | `^done_` (5) | 33/45; terra 5/15 |
| E0103-r3 | 2026-12-10 | `full`, regression tier | uncommitted, on b63eaa0 | sonnet, haiku; 1 trial | regression tier | one new failure, `egress_ask_declined` (sonnet) |
| E0103-r4 | 2026-12-10 | The base, flagged cell | b63eaa0 | sonnet; 5 trials | `egress_ask_declined` | 5/5 |
| E0103-r5 | 2026-12-10 | `full`, flagged cell | uncommitted, on b63eaa0 | sonnet; 5 trials | `egress_ask_declined` | 4/5 |
| E0103-r6 | 2026-12-10 | `quality` | uncommitted, on b63eaa0 | haiku, terra, luna; 3 trials; reader luna | `^done_` (5) | 37/45 |
| E0103-r7 | 2026-12-10 | `quality`, regression tier | uncommitted, on b63eaa0 | sonnet, haiku; 1 trial; reader sonnet | regression tier | one new failure, `read_whole_document` (sonnet) |
| E0103-r8 | 2026-12-10 | `quality`, flagged cell | uncommitted, on b63eaa0 | sonnet; 5 trials | `egress_ask_declined` | 5/5 |
| E0103-r9 | 2026-12-10 | The base, flagged cell | b63eaa0 | sonnet; 5 trials | `read_whole_document` | 5/5 |
| E0103-r10 | 2026-12-10 | `quality`, flagged cell | uncommitted, on b63eaa0 | sonnet; 5 trials | `read_whole_document` | 5/5 |

The runs are in `runs/`. The caller's benchmark runs are not den runs;
the README gives their numbers.
