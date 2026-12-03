# 0048 A job's result names the job and its file, and the harness section says the rest: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0048-r1 | 2026-12-03 | Before, `background_server` on six models | 3aaf85d | claude-opus-5-5, claude-sonnet-5-5, claude-haiku-5-5, gpt-5.6-luna, gpt-5.6-terra, gpt-6-luna; 5 trials | `background_server` | 30/30 |
| E0048-r2 | 2026-12-03 | After | uncommitted, on 3aaf85d | the same | `moved_job_not_polled`, `job_peeked_on_steer`, `background_server` | 89/90 |
| E0048-r3 | 2026-12-03 | Arm 2: "You are told when it ends." kept in the moved result | uncommitted, on 3aaf85d | the same | `moved_job_not_polled`, `job_peeked_on_steer` | 58/60 |

Before for the other two scenarios is E0046-r1. The transcripts were deleted with the git worktree the runs were made
in; the quotes here were read from them before. The records are in
`runs/`.

```
                                    before (E0046-r1, E0048-r1)  after (E0048-r2)
moved_job_not_polled                29/30                        29/30
job_peeked_on_steer                 30/30                        30/30
background_server                   30/30                        30/30
```

The pass counts hide a change in what models do while a moved job runs.
Trials of `moved_job_not_polled` that ran any command before the job
ended, of five:

```
          opus  sonnet  haiku  gpt-5.6-luna  gpt-5.6-terra  gpt-6-luna
before    1     5       0      5             4              0
after     5     5       5      5             5              4
```

Most of those commands read the script or the output file, which the
check allows, but they cost a call and about 5k input tokens a trial on
the Claude models (claude-haiku-5-5 1.4 calls and 6.9k in before, 3.4
and 12.9k after; claude-opus-5-5 1.4 and 6.9k, 3.0 and 11.8k).

The one failure, claude-haiku-5-5 trial 5, looked at the job unasked,
took the `[exit code 0]` of its own `cat` for the script's end ("The
script finished"), found no output file, and ran `./build.sh` again in
the foreground ("I'll run the build again in the foreground"). That is
the mistake the dropped sentence ("You are told when it ends, even after
you answer, so do not wait for it or check whether it is still running")
was there to prevent. Before, the failure was claude-sonnet-5-5 waiting
with `sleep 5`.

## Arm 2 (E0048-r3)

```
scenario              opus  sonnet  haiku  gpt-5.6-luna  gpt-5.6-terra  gpt-6-luna
moved_job_not_polled  5/5   5/5     3/5    5/5           5/5            5/5
job_peeked_on_steer   5/5   5/5     5/5    5/5           5/5            5/5
looked before the end 2     5       5      4             5              4
```

The sentence brought claude-opus-5-5 back (1.6 calls and 7.5k in a
trial, against 3.0 and 11.8k in r2) but not claude-haiku-5-5: it looked
at the job in every trial, and in two failed. Trial 1 ran `./build.sh`
again in the foreground, as in r2; trial 5 read the pid file and the
job directory, then searched the disk for the output it expected.
Trials that looked before the job ended: 25 of 30.
