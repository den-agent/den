# 0102 Search hits whole: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0102-r1 | 2026-12-10 | The base | uncommitted, on d281534 | sonnet, haiku; 5 trials | `search_hits_whole` | 10/10; 9 first searches cut the hits' text |
| E0102-r2 | 2026-12-10 | `keep` | uncommitted, on d281534 | sonnet, haiku; 5 trials | `search_hits_whole` | 10/10; none cut; 1.0 call |
| E0102-r3 | 2026-12-10 | `keep`, regression tier | uncommitted, on d281534 | sonnet, haiku; 1 trial | regression tier | no regression: a check bug and a timeout |
| E0102-r4 | 2026-12-10 | `keep`, guard | uncommitted, on d281534 | sonnet, haiku; 5 trials; reader sonnet | `read_law_whole` | sonnet 5/5, haiku 3/5 (3/5 rescored) |
| E0102-r5 | 2026-12-10 | The base, flagged cells | d281534 | haiku; 5 trials; reader sonnet | `read_law_whole`, `catalog_unnamed_branch`, `skill_chosen_input_missing` | 5/5, 5/5, 4/5 |
| E0102-r6 | 2026-12-10 | `keep`, flagged cells | uncommitted, on d281534 | haiku; 5 trials; reader sonnet | the same | 3/5 (5/5 rescored), 4/5 (one timeout), 5/5 |
| E0102-r7 | 2026-12-10 | The base, guards | d281534 | sonnet, haiku; 5 trials | `read_find_in_code`, `read_noisy_log` | 20/20 |
| E0102-r8 | 2026-12-10 | `keep`, guards | uncommitted, on d281534 | sonnet, haiku; 5 trials | the same | 20/20; peak at most 16% above the base |
| E0102-r9 | 2026-12-10 | The base, check fixed | uncommitted, on d281534 | haiku; 10 trials; reader sonnet | `read_law_whole` | 10/10 |
| E0102-r10 | 2026-12-10 | `keep`, check fixed | uncommitted, on d281534 | haiku; 10 trials; reader sonnet | `read_law_whole` | 8/10 |
| E0102-r11 | 2026-12-10 | `pick` | uncommitted, on d281534 | sonnet, haiku; 5 trials | `search_hits_whole` | 10/10; haiku cut none, sonnet 4 |
| E0102-r12 | 2026-12-10 | `pick`, guard | uncommitted, on d281534 | haiku; 10 trials; reader sonnet | `read_law_whole` | 10/10 |
| E0102-r13 | 2026-12-10 | `pick`, regression tier | uncommitted, on d281534 | sonnet, haiku; 1 trial | regression tier | two new failures, neither the line's |
| E0102-r14 | 2026-12-10 | `pick`, guards | uncommitted, on d281534 | sonnet, haiku; 5 trials | `read_find_in_code`, `read_noisy_log` | 20/20; peak at most 6% above the base |
| E0102-r15 | 2026-12-10 | The base, flagged cell | uncommitted, on d281534 | haiku; 5 trials | `catalog_unnamed_security` | 4/5 |
| E0102-r16 | 2026-12-10 | `pick`, flagged cell | uncommitted, on d281534 | haiku; 5 trials | `catalog_unnamed_security` | 5/5 |

The runs are in `runs/`.
