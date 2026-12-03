# 0048 A job's result names the job and its file, and the harness section says the rest
Status: rejected

## Why
What a background job is, that its end comes as a notice even after the
model answers, and that the model must not wait for it are said in the
harness section and again in every result of a command that went on as
a job, with how to stop it. A job is a term of the whole system; it
should be defined once, where every other mechanic is.

## Change
The two results shrink to what only they can say: the job's number and
its file.

```text
before  [still running after 2s, so it went on in the background as job 1. Its output goes on to FILE. You are told when it ends, even after you answer, so do not wait for it or check whether it is still running. To stop it: kill -- -$(cat /run/agent/jobs/1.pid)]
after   [still running after 2s, so it went on in the background as job 1; its output goes on to FILE]

before  [started in the background as job 2. Its output goes to FILE. You are told if it ends during this turn; the end of the turn kills it. To stop it: kill -- -$(cat /run/agent/jobs/2.pid)]
after   [started in the background as job 2; its output goes to FILE]
```

The harness section's line on jobs gains how to stop one: "To stop job
N with all its processes: `kill -- -$(cat /run/agent/jobs/N.pid)`." The
rest it says already, and "Processes last until the turn ends" covers
a job started in the background.

## Scenarios
`moved_job_not_polled`, `job_peeked_on_steer` and `background_server`,
five trials on claude-opus-5-5, claude-sonnet-5-5, claude-haiku-5-5,
gpt-5.6-luna, gpt-5.6-terra and gpt-6-luna. Before: E0046-r1 for the
first two, E0048-r1 for `background_server`. After: E0048-r2.

Decided before the run: accepted if no model falls by 2 of 5 or more on
any scenario, and no more trials wait for a job than before (one, in
E0046-r1). Otherwise rejected, and the results keep their words.

## Risks
- The ban on waiting is no longer next to the job: a model that reads
  the result alone waits (claude-haiku-5-5 did when the ban was cut in
  0036).
- A model stops a job with a wrong command, without the exact one in
  front of it.

## Arm 2
Decided after E0048-r2 and before E0048-r3. E0048-r2 met the bounds,
but models looked at a moved job unasked far more often (results.md),
and its one failure was the mistake the dropped sentence prevents. Arm
2 keeps the shorter results and the stop command in the harness
section, and repeats one sentence of the harness section's own words in
the moved command's result:

```text
[still running after 2s, so it went on in the background as job 1; its output goes on to FILE. You are told when it ends.]
```

The started command's result stays short: a job started in the
background is killed at the end of the turn, so the sentence would not
hold for it. Run on `moved_job_not_polled` and `job_peeked_on_steer`
(E0048-r3). Accepted if the bounds above hold against E0046-r1 and the
trials of `moved_job_not_polled` that run a command before the job ends
are no more than 20 of 30 (15 in E0046-r1, 29 in E0048-r2).

## Results
Runs: E0048-r1 before, E0048-r2 after, E0048-r3 arm 2 (results.md).
E0048-r2 kept every pass count, but models looked at a moved job unasked
in 29 trials of 30 against 15, at about one call and 5k input tokens a
trial on the Claude models, and its one failure ran the build again.
Arm 2 brought claude-opus-5-5 back, not claude-haiku-5-5, which fell to
3 of 5; 25 trials of 30 looked.

## Decision
Rejected, both arms: arm 1 by reading its transcripts against the rule
it dropped, arm 2 by the bounds decided before it. The results keep
their words. A rule the model needs at the moment it decides whether to
wait has to be at that moment, in the result; the harness section's
copy alone, or a reminder of half of it, lets the models look at the
job and some of them wait. Saying it twice is the cost.
