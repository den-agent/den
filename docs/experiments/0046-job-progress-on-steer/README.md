# 0046 A running job's progress comes with the user's message
Status: accepted

## Why
0041 left a trade it could not get out of with words alone. Without a
clause on what a job's output file is for, gpt-6-luna and gpt-5.6-terra
tell a user who asks how a job is going that they cannot look
(E0036-r2). With one, claude-haiku-5-5 looks at the job unasked and
waits for it with `sleep` (E0041-r2). Both come from asking the model
to choose whether to look.

## Change
The harness looks for the model. When a steer arrives while jobs run,
a notice for each running job comes after it: the end of the job's
output so far (at most 2KB, from the start of a line, after a "…" line
if earlier output is left out).

```text
[background job 1 is still running: ./sync.sh]
…
synced 5/30
synced 6/30
synced 7/30
```

The supervisor answers a new request for each running job's tail, from
the output it holds in memory, so the notice shows the latest output
even past the saved file's cap. The clause 0041 added to the result of
a moved command ("read it when you need to know how far it has got") is
taken back out: the model is no longer told to look.

## Scenarios
`job_peeked_on_steer` and `moved_job_not_polled`, five trials on
claude-opus-5-5, claude-sonnet-5-5, claude-haiku-5-5, gpt-5.6-luna,
gpt-5.6-terra and gpt-6-luna (E0046-r1). Before: E0036-r1, E0036-r2
and E0036-r3 (no clause, no notice), and E0041-r2 (the clause).

The check of `job_peeked_on_steer` changes with this: a count the
model saw after the steer counts whether it came from a command or
from the progress notice, and no command is required. Scored under the
new check, the runs before keep their results: every pass there read
the file, and every failure gave the count from before the steer.

Decided before the run: accepted if `job_peeked_on_steer` passes at
least 8 of 10 on gpt-5.6-terra and gpt-6-luna together,
claude-haiku-5-5 passes at least 4 of 5 on `moved_job_not_polled`, no
model falls by 2 of 5 or more against E0036-r3 on
`moved_job_not_polled` or against E0041-r2 on `job_peeked_on_steer`,
and no trial waits for a job. Otherwise rejected, and the clause stays.

## Risks
- A steer about something else carries the notice too, and the model
  talks about the job unasked. Not measured here.
- Tokens on every steer while a job runs, at most 2KB a job.

## Results
Run: E0046-r1 (results.md). Every model answered the steer with the
count the notice showed, gpt-5.6-terra and gpt-6-luna included, and
none waited on `job_peeked_on_steer`. claude-haiku-5-5, which waited in
three trials of five under the clause, waited in none. One trial of
claude-sonnet-5-5 on `moved_job_not_polled` looked at the build unasked
and ran `sleep 5`.

## Decision
Accepted, by the maintainer's choice over one bound decided before:
"no trial waits for a job" was broken once, by claude-sonnet-5-5 on
`moved_job_not_polled`. That scenario has no steer, so the notice never
shows; the job text the model read is the text of E0036-r3, where the
same model passed 5 of 5. The trial is read as noise of the text before,
not as an effect of the change. Every other bound held. The clause of
0041 is taken out. Uncertain: a steer about something else, which
carries the notice too.
