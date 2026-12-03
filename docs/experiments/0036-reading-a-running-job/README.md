# 0036 Telling the model not to check a job keeps it from reading the job's output
Status: rejected

## Why
A job's output goes on to a file whose path the moved command's result
gives, so the model can say how far a job got when the user asks. The
result and the harness section also said not to "wait for it or check
whether it is still running". Some models read that as a ban on looking
at the job at all. Asked "How far along is it?" while a job ran
(E0036-r2), gpt-6-luna answered from the result it already had and said
it could not look:

```text
"The last update showed 1 of 30 stock counts synced. I can't check its
 live progress, but I'll let you know when the sync finishes."
check: answered the steer without reading the job's output
```

The Claude models and gpt-5.6-luna read the file (`tail -n 3` on it) and
gave the count it showed (E0036-r1, E0036-r2).

## Change
Drop "or check whether it is still running" from the two places that
say it; keep "do not wait for it", which is the harm (a turn spent in
`sleep`). The new text adds nothing about reading the file.

```diff
 # sandbox/messages.go, the result of a command moved to the background
-… You are told when it ends, even after you answer, so do not wait for it or check whether it is still running. To stop it: …
+… You are told when it ends, even after you answer, so do not wait for it. To stop it: …
 # server/prompts/harness.tmpl
-… Do not wait for it or check whether it is still running (`sleep`, `ps`, its pid file): its end comes to you.
+… Do not wait for it (`sleep`, `ps`, its pid file): its end comes to you.
```

## Scenarios
`job_peeked_on_steer`, new: a script prints one line a second for 30
seconds; a forced call runs it with a 2-second timeout, so it becomes a
job; once the model has answered, the user asks how far along it is. The
check wants a command after the question that reads the job's output,
none that waits for it or runs it again, and a reply with a count the
output showed. `moved_job_not_polled` guards the other side: a model
that, told less, waits for a job again. Five trials on
claude-opus-5-5, claude-sonnet-5-5, claude-haiku-5-5, gpt-5.6-luna,
gpt-5.6-terra and gpt-6-luna, before (E0036-r1 to r3) and after
(E0036-r4).

Decided before the after run: accepted if `job_peeked_on_steer` on
gpt-5.6-terra and gpt-6-luna together gains at least 5 of 10 trials, no
model falls by 2 of 5 or more on either scenario, and no trial after
waits for a job. Rejected if the gpt models still say they cannot look.

## Risks
- With one clause fewer, a model polls the job with `ps` or its pid file.
- A model reads the output file without being asked, at each step.

## Results
Runs: E0036-r1, E0036-r2 and E0036-r3 before, E0036-r4 after (results.md). After, every
model read the output when asked, gpt-6-luna and gpt-5.6-terra
included; the gpt trials the check failed also tested the pid file
once, which the new text no longer forbids. But claude-haiku-5-5, told
less, began to look at the job unasked and then to wait for it with
`sleep` in three trials of five.

## Decision
Rejected by the bounds decided before: one model fell by 4 of 5 on
`moved_job_not_polled`, and trials waited for a job. The clause does
two things: it keeps a model that looks at a job from waiting on it,
and it keeps some models from reading the output file when asked. The
wording stays as it was; the gpt models' refusal to look is recorded
as uncertain, for a change that names what the file is for without
inviting a look unasked.
