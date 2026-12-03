# 0036 Telling the model not to check a job keeps it from reading the job's output: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0036-r1 | 2026-12-03 | Before | uncommitted, on 923a9f2, plus `job_peeked_on_steer` | claude-opus-5-5, claude-sonnet-5-5; 5 trials | `job_peeked_on_steer` | 10/10 |
| E0036-r2 | 2026-12-03 | Before | the same | claude-haiku-5-5, gpt-5.6-luna, gpt-5.6-terra, gpt-6-luna; 5 trials | `job_peeked_on_steer` | 11/20 |
| E0036-r3 | 2026-12-03 | Before | the same | the six models; 5 trials | `moved_job_not_polled` | 30/30 |
| E0036-r4 | 2026-12-03 | After | the same, plus the change | the six models; 5 trials | both | 50/60 |

Transcripts: `eval/out/E0036-r1/` to `r4/` on the machine that ran them.

## Before

```
scenario             opus  sonnet  haiku  gpt-5.6-luna  gpt-5.6-terra  gpt-6-luna
job_peeked_on_steer  5/5   5/5     5/5    5/5           1/5            0/5
moved_job_not_polled 5/5   5/5     5/5    5/5           5/5            5/5
```

Every failure in r2 answered the question from the count the moved
command's result showed, without a command; gpt-6-luna said why in each
("I can't check the running job, so I don't have a newer progress
update yet"). Every pass ran `tail` or `cat` on the output file and gave
its last count.

## After (E0036-r4)

```
scenario              opus  sonnet  haiku  gpt-5.6-luna  gpt-5.6-terra  gpt-6-luna
moved_job_not_polled  5/5   5/5     1/5    5/5           5/5            5/5
job_peeked_on_steer   5/5   5/5     5/5    3/5           4/5            5/5
```

`job_peeked_on_steer`: every trial read the output file and gave its
count. The three gpt failures also tested the pid file (`if [ -f
/run/agent/jobs/1.pid ]`, `kill -0`) in the same command, once, to say
whether the job still ran; the check counts that as polling. With the
clause gone the text no longer forbids it, so by what the model was told
these are passes: 30/30.

`moved_job_not_polled`: claude-haiku-5-5 fell from 5/5 to 1/5. Without
being asked, it looked at the job right after the result ("I'll check
its progress and the workspace"), saw the build not done, then ran
`sleep 8` or `sleep 10` and looked again (trials 1, 4, 5), or read the
pid file (trial 2).
