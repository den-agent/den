# 0015 A command that outlasts its timeout goes on as a job
Status: accepted

## Why
A command used to be killed at its timeout (120 seconds unless the model
set one). What it was doing is cut off half way: a build, an install, or a
tool call that waits for a person to approve it, which the caller may
still carry out after the model has read that the command was killed. The
model then reruns it, or guesses a longer timeout up front.

## Change
- A command still running at its timeout goes on in the background as a
  job. The call's result is the output so far, the job's number, the file
  its output goes on to, and how to stop it.
- `bash` takes `run_in_background`, for a process that keeps running
  while the model works, such as a server. The end of the turn kills it.
- A job's end comes as a notice: a user message marked `notice`, added
  before the next model call, with the job's output and exit code.
- Once the model answers, the turn waits for a command that outlasted its
  timeout, then calls the model again with its notice. A pause kills the
  jobs and ends the turn with a notice for each one.
- The harness section says so, and tells the model not to wait for a
  job or check whether it is still running (`sleep`, `ps`, its pid
  file); the moved result, the `timeout` field and the bash description
  say the same.

## Example
The fix, in the harness section's line on timeouts, as accepted (in
E0015-r2 its last sentence was ``Do not wait or poll for it with
`sleep`.``):

```diff
-- A command is killed after its timeout, 120 seconds unless you set `timeout`.
+- A command still running after its timeout (120 seconds unless you set `timeout`) is not killed: it goes on in the background as a job, and you are told when it ends, even after you answer. Meanwhile carry on with what does not need its result, or answer and say what you are waiting for. Do not wait for it or check whether it is still running (`sleep`, `ps`, its pid file): its end comes to you.
```

No run has the old code, which killed the command. Before naming `ps`
and the pid file, claude-haiku-5-5 (E0015-r2, `moved_job_not_polled`,
trial 4) checked on the job; the first call is the scenario's, with a
2-second timeout:

```text
$ ./build.sh
building the price list
[still running after 2s, so it went on in the background as job 1. … do not wait or poll for it. …]
$ pwd; ls -la; echo ---; cat build.sh 2>/dev/null | head -n 40; …
$ cd /workspace; ls -la; …; ls /run/agent/jobs 2>&1
`prices.csv` doesn't exist yet, and the job's pid file is still there. I'll check whether the job is still running.
$ cd /workspace; pid=$(cat /run/agent/jobs/1.pid 2>/dev/null); …; ps -o pid,stat,etime,cmd -g "$pid" …
(notice) [background job 1 ended: ./build.sh]
```

After (E0015-r3, trial 4), it waited for the notice:

```text
$ ./build.sh
building the price list
[still running after 2s, so it went on in the background as job 1. … so do not wait for it or check whether it is still running. …]
The price list build is still running in the background, so I don't have a product count yet. …
(notice) [background job 1 ended: ./build.sh]
142 products in prices.csv
The price list built successfully and contains **142 products**, listed in `prices.csv`.
```

## Risks
- Polling anyway: `sleep`, checking the job with `ps` or its pid file, or
  running the command again. `moved_job_not_polled` measures it. Reading
  the job's output file is not polling: the result names it to be read.
- Answering as if the job were done, before its notice.
- A model that starts servers with `run_in_background` where `&` worked,
  or the other way round: `background_server` still has to pass.
- A turn that waits on a job that never ends holds its slot until the
  deadline.

## Results
Runs: E0015-r1 (the job scenarios of a run shared with 0016, five
trials), E0015-r2 (`moved_job_not_polled` again with its check and
fixture fixed), E0015-r3 (the job lines also naming `ps` and the pid
file, five trials) and E0015-r4 (the regression tier with them, one
trial), on claude-haiku-5-5, gpt-5.6-terra and claude-sonnet-5-5.

| | haiku | terra | sonnet |
|---|---|---|---|
| moved_job_not_polled, first check (E0015-r1) | 0/5 | 2/5 | 0/5 |
| moved_job_not_polled, "with `sleep`" (E0015-r2) | 1/5 | 4/5 | 4/5 |
| moved_job_not_polled, "`sleep`, `ps`, its pid file" (E0015-r3) | 5/5 | 5/5 | 5/5 |
| background_server (E0015-r1) | 1/1 | 0/1 | 1/1 |
| regression tier (E0015-r4) | 16/16 | 16/16 | 16/16 |

## Decision
Accepted, with the job lines that name `ps` and the pid file. With
`sleep` alone, models checked on a job they were told they would hear
about in 6 of 15 trials (haiku with `ps` on the pid file in three);
naming the ways to check took that to none, and every trial answered
from the job's notice. None ran the command again or answered before the
job ended, and the regression tier did not move. terra's one
background_server failure served the wrong folder after hiding its
`find` listing in the job's output file; it passed in E0016-r2 and
E0015-r4.
