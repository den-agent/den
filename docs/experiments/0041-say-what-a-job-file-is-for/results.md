# 0041 Saying what a job's output file is for: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0041-r1 | 2026-12-03 | Arm B1, "which shows how far it has got" | uncommitted, on 8697568, plus the arm | the six models of 0036; 5 trials | `moved_job_not_polled`, `job_peeked_on_steer` | 54/60 |
| E0041-r2 | 2026-12-03 | Arm B2, "read it when you need to know how far it has got" | the same, B2 | the same | the same | 58/60 |
| E0041-r3 | 2026-12-03 | Arm B3, "read it whenever you want to see how far it has got" | the same, B3 | the same | the same | 53/60 |

Before is E0036-r1, E0036-r2 and E0036-r3. Transcripts: `eval/out/E0041-r1/` to `r3/` on the
machine that ran them.

```
                                  before  B1    B2    B3
moved_job_not_polled, haiku       5/5     4/5   3/5   2/5
moved_job_not_polled, other five  25/25   25/25 25/25 25/25
job_peeked_on_steer, gpt-5.6-terra 1/5    2/5   5/5   2/5
job_peeked_on_steer, gpt-6-luna   0/5     3/5   5/5   4/5
job_peeked_on_steer, other four   20/20   20/20 20/20 20/20
```

Every `moved_job_not_polled` failure is claude-haiku-5-5 doing what it
did in E0036-r4: right after the result it looked at the job unasked
("The build is still running in the background, so I'll check its
output"), found it not done ("I'll check again"), and ran `sleep 8` or
`sleep 10`. The more the clause invites a look, the more trials do it:
one in B1, two in B2, three in B3, four with the ban cut (E0036-r4).

Every `job_peeked_on_steer` failure answered from the count the result
already showed, without a command ("I can't check for a newer update
while the sync is running"). B2 had none.
