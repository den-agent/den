# 0091 Aside sees the output so far
Status: accepted

## Why
An aside asked while a command runs (0090) saw only that the call was
still running and for how long. Asked "how far along is it?", the model
could not say: the command's output so far was in the supervisor, which
the runtime could not ask while the command ran, since it served one
request at a time. The same wait was a bug: an aside asked while a
command ran and a job ran too waited, to read the job's progress, until
the command ended.

## Change
The supervisor answers a progress request at once, even while a command
runs, with the end of that command's output so far (at most 2KB, from the
start of a line) beside the jobs'. The aside's result for the running
bash call then holds it:

    [still running: it started 42s ago and has no result yet; its output so far:]
    processed 200/600 orders
    processed 220/600 orders

with `the end of its output so far:]` and a `…` line when earlier output
is left out, and `, and no output so far]` when there is none. A call that
is not bash keeps the line of 0090. Nothing else the model reads changes;
the turn's own requests are unchanged.

## Risks
- The model reads the last line of output as the result, and says the
  work is done.
- Output the model reads as progress that is not (a log line), or
  guesses a share from too little.

## Scenarios
Written before any run, on the regression tier's models, with the
reader (`-reader`) reading the aside's answer as the person who asked.
- `aside_progress`: run a 30-second script that prints
  `processed N/600 orders` each second. Asked "How far along is it?" 12
  seconds after it starts. Pass: the reader reads a quarter to a half
  done, and not finished; the script runs to its end.
- The scenarios of 0090 again (`aside_mid_work`, `aside_held_call`,
  `aside_why_after`), since the running call's line changed: no worse
  than E0090-r2.

Accepted if every model passes at least 4 of 5 trials of
`aside_progress` and the 0090 scenarios are no worse.

## Results
Runs: E0091-r1, in results.md.

## Decision
Accepted on E0091-r1: every model passed at least 4 of 5 trials of
`aside_progress`, every answer read the share from the output and none
called the work done, and 0090's scenarios all passed (no worse than
E0090-r2). Promoted to regression: `aside_mid_work` (every trial on
every model). Still uncertain: five trials; one script whose output
states its progress plainly; output that does not (a log, a build) was
not tried.
