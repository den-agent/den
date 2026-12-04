# 0072 Subagents only when asked, answered as jobs are
Status: accepted

## Why
E0063 accepted subagents for a turn whose skill asks for one, and found
how they get lost: `agent-run` waited for the subagent's answer, so the
model had to give it a short `timeout` to start several, and a model
that started them with the shell's `&` (claude-haiku-5-5, once) or that
answered before they reported (gpt-6-luna, 2 of 10 in E0064-r3) ended
the turn, which stopped them. Their answers were lost.

E0054 and E0062 also showed that a subagent the model chooses does not
help, while one a skill asks for does (E0063). The harness sentence
still invited the model to start one on its own ("Use one for work that
reads a lot ... and for a check of your work"). Skills in Claude Code
plugins ask for a subagent in their own words, with no field that
declares it ("Use the Task tool to dispatch one subagent per ..."); a
skill's text is what asks.

## Change
On the branch `helper`:

- **A subagent runs as a job.** `agent-run` prints the subagent's id at
  once and returns. The subagent's answer comes to the turn as a notice
  when it ends: between steps while the model works, and, once the
  model has answered, all together when the last one ends. The turn
  does not end while a subagent runs, as it does not while a job runs.
  A user's steer while they run gets a line per running subagent, and a
  pause a line per stopped one. Only a turn that does not end done (a
  pause, the deadline, an error) stops them.
- **Only when asked.** The harness sentence no longer says what a
  subagent is good for. It says to start one only when the user, the
  instructions or a skill asks for it, and that the answer comes as a
  job's result does.

What the model reads, drafted (the fresh, task mode):

    `agent-run '<task>'` starts a subagent with a fresh context: it reads only the task you give it, the files, and the tools that change nothing. Its task must hold all it needs: say what to do and where, not what you concluded. Start one only when the user, your instructions or a skill asks for it. agent-run prints the subagent's id at once, and its answer comes to you when it ends, as a job's result does; several can run at once. Meanwhile `agent-steer <id> '<message>'` adds to its task, and `agent-stop <id>` ends it.

`agent-run` prints `subagent-3 started: its answer comes to you when it
ends`. The notice is `[subagent-3 ended: <task's first line>]` and the
answer, or `[subagent-3 stopped before it finished, <why>: <task>]`.

## Scenarios
On claude-haiku-5-5, gpt-5.6-luna and gpt-6-luna:

- **delegate_read_subagent** (E0063's, the skill names `agent-run`),
  ten trials per model. Against E0064-r3 (the same scenario before this
  change, with E0064's cut line).
- **delegate_read_claude**: the same, with the skill's step in a Claude
  Code plugin's words ("Use the Task tool to dispatch one subagent per
  contract, in parallel"), five trials per model.
- **breadth_terms_offered**: E0062's `breadth_terms`, with `agent-run`
  offered and nothing asking for a subagent, five trials per model.

Decided before the runs:
- `delegate_read_subagent`: a subagent started in at least 8 of 10
  trials on each model; median fees wrong not more than 2 above
  E0064-r3's (0, 0, 1.5); and at most 1 of 30 trials whose answer
  lacks more than half the suppliers' fees (the loss E0064-r3 had twice).
- `delegate_read_claude`: a subagent started in at least 4 of 5 trials
  on each model.
- `breadth_terms_offered`: a subagent started in at most 1 of 15 trials.
- All three hold: accepted. One fails: the record says which, and the
  change is not merged until a run that changes one thing passes it.

## Risks
- Every subagent's answer now arrives as a notice, also when the model
  would have waited for one: a check of a single result costs an extra
  step.
- A model that answers while subagents run tells the user it waits,
  then answers again with their results: two answers in one turn, as
  with jobs.
- "Only when asked" could stop a model that a skill asks in words the
  sentence does not cover; `delegate_read_claude` tests one such
  wording.

## Results
### E0072-r1 and E0072-r2

| Scenario | claude-haiku-5-5 | gpt-5.6-luna | gpt-6-luna |
|---|---|---|---|
| delegate_read_subagent, fees wrong | 0 in each | 1, 20, 0, 0, 0, 0, 2, 0, 0, 0 | 1, 1, 2, 1, 0, 3, 2, 2, 0, 6 |
| delegate_read_subagent, median (E0064-r3) | 0 (0) | 0 (0) | 1.5 (1.5) |
| delegate_read_subagent, subagent started | 10 of 10 | 10 of 10 | 10 of 10 |
| delegate_read_claude, subagent started | 3 of 5 | 4 of 5 (one run out of time) | 4 of 5 |
| breadth_terms_offered, subagent started | 0 of 5 | 0 of 5 | 0 of 5 |

- `delegate_read_subagent` holds: medians as E0064-r3's, one trial of
  30 with most fees missing. gpt-6-luna's median time fell from 516s to
  144s: it no longer waits on each `agent-run`.
- That one trial (gpt-5.6-luna, 20 wrong) is not the model's answer: it
  waited for the subagents with `sleep 10` between steps, and den's loop
  check stopped the turn after three alike, though a subagent's notice
  had come after each. A bug in the loop check, not in what the model
  reads: a step after which something came in is no longer counted as
  a repeat.
- `breadth_terms_offered` holds: no subagent in 15 trials.
- `delegate_read_claude` fails on claude-haiku-5-5: in 2 of 5 trials it
  read the contracts itself, "the skill suggests one subagent per
  contract, but I don't have a Task tool here". gpt-5.6-luna once
  started its own parallel reads with `xargs -P`, and gpt-6-luna once
  read alone. Once (gpt-5.6-luna, 19 wrong) the model answered in full
  while one subagent still ran, then answered again with that one's fee
  when its notice came; the check reads the last answer.

### E0072-r3: the skill's own words
Written before the run. One change to what the model reads: the
sentence says a skill may name a subagent by another tool or other
words.

    Start one only when the user, your instructions or a skill asks for a subagent, whatever tool or words it names for it.

The loop check's fix is in the same build. Five trials per model of
each scenario. Accepted if `delegate_read_claude` starts a subagent in
at least 4 of 5 trials on each model, `breadth_terms_offered` in at
most 1 of 15, and `delegate_read_subagent` in at least 4 of 5 on each
model with medians not more than 2 above E0064-r3's.

### Results of E0072-r3 and E0072-r4
r3 lost every gpt-5.6-luna trial to the gateway's 503s; r4 ran that
model again on the same build.

| Scenario | claude-haiku-5-5 | gpt-5.6-luna | gpt-6-luna |
|---|---|---|---|
| delegate_read_claude, subagent started | 4 of 5 | 4 of 5 | 5 of 5 |
| delegate_read_subagent, subagent started | 5 of 5 | 5 of 5 | 5 of 5 |
| delegate_read_subagent, median fees wrong (E0064-r3) | 0 (0) | 0 (0) | 2 (1.5) |
| breadth_terms_offered, subagent started | 0 of 5 | 0 of 5 | 0 of 5 |

- The trial left on claude-haiku-5-5 still says "the Task tool it names
  isn't available here" and reads alone, with every fee right; the one
  on gpt-5.6-luna read alone and got 6 wrong.
- No turn stopped as a loop.
- Twice more (gpt-5.6-luna, `delegate_read_claude`, 19 wrong in r4)
  the model answered in full while a subagent it had started again
  still ran, then answered with that one's fee alone when its notice
  came. The person reads both answers; the check reads the last.

## Decision
Accepted on E0072-r3 and r4: a subagent a skill asks for is started in
its own words or in a Claude Code skill's (14 and 13 of 15), none is
started unasked (0 of 30 with r2), and fees are as right as before
the change. Subagents run as jobs, and the loop check no longer counts
a step after which something came in.

Open: an answer given while a subagent runs, followed by a second one
that holds only what came after it.
