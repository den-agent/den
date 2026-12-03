# 0046 A running job's progress comes with the user's message: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0046-r1 | 2026-12-03 | After: the progress notice, the 0041 clause taken out | uncommitted, on 99c68d8 | claude-opus-5-5, claude-sonnet-5-5, claude-haiku-5-5, gpt-5.6-luna, gpt-5.6-terra, gpt-6-luna; 5 trials | `moved_job_not_polled`, `job_peeked_on_steer` | 59/60 |

Before is E0036-r1, E0036-r2, E0036-r3 and E0041-r2. The transcripts were deleted with the git worktree the runs were made
in; the quotes here were read from them before. The records are in
`runs/`.

```
                                   no clause  clause    notice
                                   (E0036)    (E0041-r2) (E0046-r1)
moved_job_not_polled, haiku        5/5        3/5       5/5
moved_job_not_polled, sonnet       5/5        5/5       4/5
moved_job_not_polled, other four   20/20      20/20     20/20
job_peeked_on_steer, gpt-5.6-terra 1/5        5/5       5/5
job_peeked_on_steer, gpt-6-luna    0/5        5/5       5/5
job_peeked_on_steer, other four    20/20      20/20     20/20
```

`job_peeked_on_steer`: every trial gave the count the notice showed
("It's synced 4 of 30 stock counts so far (about 13%) and is still
running."). 24 of 30 answered from the notice alone; 6 also read the
output file once. None waited.

`moved_job_not_polled`: the one failure, claude-sonnet-5-5 trial 2,
looked at the build unasked, then ran `sleep 5` and looked again. That
scenario has no steer, so no notice: the job text the model read is
the text of E0036-r3, where the same model passed 5 of 5.
claude-haiku-5-5, which waited in three trials of five under the
clause, waited in none.
