# 0041 Saying what a job's output file is for
Status: superseded by 0046

## Why
Asked how far a running job had got, gpt-6-luna and gpt-5.6-terra
answered from the result they already had and said they could not look
(E0036-r2): they read "do not wait for it or check whether it is still
running" as a ban on the output file too. Dropping "or check whether it
is still running" fixed them, but claude-haiku-5-5 then looked at the
job unasked and waited for it with `sleep` (0036, rejected). This keeps
the ban and adds what the file is for.

## Change
One clause after the file's path in the result of a command moved to
the background (`sandbox/messages.go`); the harness section is
unchanged. Three arms, chosen before any run, from the barest fact to
the widest leave:

```text
B1  Its output goes on to FILE, which shows how far it has got.
B2  Its output goes on to FILE; read it when you need to know how far it has got.
B3  Its output goes on to FILE; read it whenever you want to see how far it has got.
```

The rest of the result stays: "You are told when it ends, even after you
answer, so do not wait for it or check whether it is still running."

## Scenarios
`job_peeked_on_steer` and `moved_job_not_polled` (see 0036), five trials
on claude-opus-5-5, claude-sonnet-5-5, claude-haiku-5-5, gpt-5.6-luna,
gpt-5.6-terra and gpt-6-luna; before is E0036-r1, E0036-r2 and E0036-r3. One
run per arm: E0041-r1 (B1), E0041-r2 (B2), E0041-r3 (B3).

Decided before the runs: an arm passes if `job_peeked_on_steer` on
gpt-5.6-terra and gpt-6-luna together gains at least 5 of 10 trials, no
model falls by 2 of 5 or more on either scenario, and no trial waits for
a job. The check is the same as in 0036: since the ban stays, a test of
the pid file still fails. Of the arms that pass, the narrowest is
accepted (B1, then B2, then B3). None passing: rejected, and the wording
stays.

## Risks
- A model reads the clause as leave to look unasked, then waits (B3
  most).
- The clause and the ban read as a contradiction, and a model follows
  one at random.

## Results
Runs: E0041-r1 (B1), E0041-r2 (B2) and E0041-r3 (B3) (results.md). No
arm met the bounds. B1 gained 4 of 10 on the gpt models and one trial
waited; B2 gained 9 of 10, every model read the file when asked, but
claude-haiku-5-5 fell by 2 of 5 and two trials waited; B3 gained 5 and
claude-haiku-5-5 fell by 3. The fall follows how much the clause invites
a look, and the trials that waited all looked unasked first.

## Decision
B2 is accepted, by the maintainer's choice over the bounds decided
before: it gained 9 of 10 on the gpt models and every model read the
file when asked, while claude-haiku-5-5 fell by 2 of 5 on
`moved_job_not_polled` and two trials waited (`sleep 8`, then the
answer). The bounds weighed both failures alike; they are not alike. A
model that waits a few seconds still answers right; a model that tells
the user it cannot look at a job says something false about what it can
do. B1 fixed too little, and B3 brought more waiting than B2 and fixed
less. Uncertain: claude-haiku-5-5 looking at a job unasked, which a
harness that gives a running job's progress itself when the user writes
could remove.

Superseded by 0046: the harness gives a running job's progress with the
user's message, and the clause is taken out again.
