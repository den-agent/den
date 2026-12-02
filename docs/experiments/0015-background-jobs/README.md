# 0015 A command that outlasts its timeout goes on as a job
Status: proposed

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
- The harness section says so, and tells the model not to wait or poll
  for a job with `sleep`; the `timeout` field and the bash description
  say the same.

## Risks
- Polling anyway: `sleep`, reading the job's output file, or running the
  command again. `moved_job_not_polled` measures it.
- Answering as if the job were done, before its notice.
- A model that starts servers with `run_in_background` where `&` worked,
  or the other way round: `background_server` still has to pass.
- A turn that waits on a job that never ends holds its slot until the
  deadline.

## Results
Not measured. Plan: `moved_job_not_polled` with five trials, and the
regression tier with one, on claude-haiku-5-5, gpt-5.6-terra and
claude-sonnet-5-5.

## Decision
