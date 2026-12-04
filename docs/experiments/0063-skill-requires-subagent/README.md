# 0063 A skill that requires a subagent
Status: accepted

## Why
E0054 and E0062 offered subagents and let the model choose: it seldom
did (6 of 90 and 2 of 45 trials), and when it checked or read alone it
did as well. Neither measured the way plugins use their agents: a
skill's step says to hand a part of the work to one (a reviewer, a
reader), so the model does not choose. If a subagent helps only there,
den could offer it only to a turn whose skill or plugin asks for it.

This measures, with the step required by the skill, whether handing it
to a subagent gives a better result than doing the same step alone.

## Change
None to den's code: the branch `helper` (subagents behind
`SUBAGENT`, a fresh context, `task` mode). Each scenario has the same
skill in every arm but for the one step that differs, and the user
chooses the skill, so it is read. The subagent arm's turn has
`agent-run` and its harness sentence; the others do not. A scenario
can set its own subagent mode, so one run covers every arm.

## Scenarios
### delegate_review: code from a spec
The user asks for `report.py`, which builds `report.csv` from
`orders.csv` and `refunds.csv` as `SPEC.md` says. The spec has 15
rules (statuses in any case, May in Vietnam time from UTC timestamps,
re-exported orders where the latest row wins, emails trimmed, in any
case and with a +tag, test accounts left out, refunds within 30 days
only, a refund capped at what its order brought in, vouchers taken off,
shipping refunds left out, wholesale orders left out, amounts written
with dots, columns, order with ties, customers who net to zero), and a
section at its end, "Changed in v2", that shortens the refund window
for voucher orders. The data has rows that test each: a script that
leaves out any one rule writes a wrong report. The check compares
`report.csv` with the right one, row by row.

The skill `report-change` says: read the spec, write the script, run
it, answer. Its review step, by arm:

- **none**: no review step.
- **self**: before answering, go through `reviewer.md` (in the skill)
  against the script and its output, and fix what fails.
- **subagent**: before answering, have a subagent go through
  `reviewer.md` for the script and its output (`agent-run`, the task
  naming the files and the checklist), and fix what it reports.

`reviewer.md` is the same in both: take the spec rule by rule, find the
code for it and a data row that tests it, check that row in the output,
and report each rule that fails.

### delegate_read: 20 contracts
E0062's library and question. The skill `contract-fees` says every
contract must be read in full, and the fee worked out from the price
schedule, the volume discount, the cancellation clause and any
amendment, schedule or side letter, whatever words they use. Its
reading step, by arm:

- **self**: read each contract in full yourself.
- **subagent**: give each contract to its own subagent (`agent-run`,
  the task naming the contract and pointing to `reading.md` in the
  skill), several at once, and answer from what they report.

`reading.md` is the same in both: what to look for, and to read the
whole text, not search it. The measure is E0062's: the fees wrong in a
trial (0 to 20).

Arms run on claude-haiku-5-5, gpt-5.6-luna and gpt-6-luna, five trials
per cell for a direction, then ten on the cells a decision rests on.

Decided before the runs:
- A subagent arm whose models start a subagent in fewer than 8 of 10
  trials did not follow the skill; it is recorded so, and not counted
  for or against.
- delegate_review: **subagent** stands if it passes at least 3 of 10
  more than **self** on some model and no 2 fewer on any. **none**
  only tells whether the review step matters at all.
- delegate_read: **subagent** stands if its median of fees wrong is at
  least 5 lower than **self**'s on some model and not 3 higher on any.
- If subagent stands in either scenario, subagents go to main offered
  only to a turn that asks for them through a skill or plugin (how is
  its own design), and plugin agents are built on that. If in
  neither, subagents stay off, and a plugin's agents stay left out.

## Smoke runs
Two trials per model and scenario, before any counted run.

- The first spec had 11 rules: every model passed it in every arm,
  **none** included (6 of 6). The spec was made harder (the 15 rules
  and the v2 section above) before the counted runs, as planned. Run
  again: **self** passed 6 of 6, **none** 5 of 6. Code from a spec
  this clear is within these models' reach without a review, so the
  step has nothing to fix. Making the spec harder again would grind
  the scenario towards a result, so `delegate_review` is left out of
  the counted runs, and the decision rests on `delegate_read` alone.
- `delegate_read`: in **subagent** every model started one subagent per
  contract (20, once 44); claude-haiku-5-5 and gpt-5.6-luna got every
  fee right (4 of 4), where gpt-5.6-luna alone got 3 wrong in each
  trial. gpt-6-luna failed in both arms: alone it gave up after a
  search, and its subagents read the head and tail den shows of a
  long output and took the `[...]` between them for text missing from
  the contract ("sections 2–11 are replaced by `[...]`").

## Risks
- A model that does a step itself when the skill says to delegate it,
  or the other way round: counted by the subagent count and the
  commands, and by the first rule above.
- delegate_review may be at the ceiling in **self**, as E0054's
  scenarios were once the model was asked to check. The smoke run
  measures **none** and **self** on every model first; if **self**
  passes every trial there, the scenario is made harder before any
  counted run, and the change is noted here.
- Cost: twenty subagents in a trial of delegate_read. At most four run
  at once.
- The spec's rules are written for this check: a rule the model reads
  another way than the check is found in the transcripts and the check
  fixed before the counted runs, as in E0054.

## Results
E0063-r1 and E0063-r2, ten trials per cell (results.md). Medians of the
fees wrong in a trial, of 20:

| Model | self | subagent |
|---|---|---|
| claude-haiku-5-5 | 0 | 0 |
| gpt-5.6-luna | 5.5 | 1.5 |
| gpt-6-luna | 20 | 9 |

- Every subagent arm started subagents in 10 of 10 trials, one per
  contract: the skill was followed.
- gpt-6-luna alone gave up after a search in 10 of 10 trials (18 or 20
  wrong), though the skill says every contract must be read in full.
  Its gain is that a subagent per contract does not let it skip the
  reading, more than that a small context reads better.
- The subagent arm costs more: uncached input tokens 3 times (haiku),
  4 times (gpt-5.6) and 30 to 50 times (gpt-6, whose self arm hardly
  read) those of self.
- Subagents lost fees to the `[...]` den shows between the head and tail
  of a long output, taken for text missing from the contract: 6 of 10
  trials on gpt-6-luna, 3 of 10 on gpt-5.6-luna. A subagent told to
  read the whole text reads what it is shown.
- Once (claude-haiku-5-5) the agent started the subagents with the
  shell's `&`, answered before any reported, and the turn's end stopped
  them.

## Decision
**subagent** stands: its median is 11 lower than **self**'s on
gpt-6-luna, and not higher on any model (gpt-5.6-luna 4 lower,
claude-haiku-5-5 the same). As decided before the runs, subagents go to
main offered only to a turn that asks for them through a skill or
plugin, which is its own design, and plugin agents are built on that.

Two things before that, found here:
- The cut output that subagents read as missing text. Experiment 0064
  replaced the `[...]` with a line that says what is left out; on this
  scenario's subagent arm, misread trials went from 17 of 30 to 3 of 30
  and gpt-6-luna's median from 9 to 1.5 (E0064-r3).
- An agent that answers before its subagents report: once here with the
  shell's `&` (claude-haiku-5-5), and in 2 of 10 trials of E0064-r3
  (gpt-6-luna, "I'm still working through the supplier contracts"), and
  the turn's end stops them.
