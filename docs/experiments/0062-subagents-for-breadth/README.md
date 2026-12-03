# 0062 Subagents for work that reads a lot
Status: rejected

## Why
E0054 measured one use of a subagent, a check of the model's own work,
and the model did that as well alone. The other use other harnesses
give is breadth: work that reads many sources, where each subagent
reads some of them and the agent gets back only what they come down
to, so its own context stays small and several read at once.

den already keeps much out of the context: output past a few KB goes to
a file, and the model reads the part it needs. Compaction summarises
the conversation once it grows past `COMPACT_AT`. So this measures
whether a subagent adds anything to those two, on work where each
source has to be read in full to get its answer, and whether a
compaction in the middle of that work loses what was read.

The user also wants two kinds of subagent: one with a fresh context,
which needs the agent to write a full task, and a fork, which reads the
conversation so far and needs only the task. This measures each, and
whether the model chooses between them well.

## Change
On the branch `helper`, where `agent-run`, `agent-steer` and
`agent-stop` already are (E0054, renamed subagent there):

- **A fork.** `agent-run --fork '<task>'` starts a subagent whose
  history is the turn's history and the steps the turn has finished,
  then one user message: the task. The step running `agent-run` is not
  in it. The rest is a subagent as in E0054: its own sandbox with the
  workspace read-only, the read-only tools only, its own system prompt
  (so a fork does not share the turn's prompt cache), compaction at the
  same `COMPACT_AT`, its answer printed by `agent-run`.
- **Which the model gets**, by the runtime's `SUBAGENT_FORK`
  (`server.Config.SubagentFork`): unset, `agent-run` starts a fresh
  subagent and refuses `--fork`; `always`, every `agent-run` forks;
  `choose`, both are offered.
- **What the turn reads.** E0054's sentence named only a check of the
  work, so a model would not reach for `agent-run` to read sources.
  Each arm's sentence names both uses. Drafted, to be rendered by the
  golden files:

  Fresh:

      `agent-run '<task>'` starts a subagent with a fresh context: it reads only the task you give it, the files, and the tools that change nothing, and prints its answer. Use one for work that reads a lot but comes down to a short answer, so your own context stays small, and for a check of your work that your own reasoning does not lean on. Its task must hold all it needs: say what to do and where, not what you concluded.

  Fork:

      `agent-run '<task>'` starts a subagent that reads this conversation so far and then the task, works with the files and the tools that change nothing, and prints its answer. Use one for work that reads a lot but comes down to a short answer, so your own context stays small.

  Choose: the fresh sentence, then:

      `agent-run --fork '<task>'` starts one that reads this conversation so far and then the task: use it when the task needs what this conversation knows, and a fresh one for a check of your work.

  Then, in every arm, as now:

      It prints the subagent's id first. To carry on while it runs, give the command a short `timeout`, so it goes on as a job: several can run at once, and meanwhile `agent-steer <id> '<message>'` adds to its task, and `agent-stop <id>` ends it.

  One wording per arm, written before the runs and not changed during
  them.
- **The record** counts the subagents a trial started (`subagents`),
  how many with `--fork` (`forks`), and the largest request of the
  turn's own model (`peak_input_tokens`), besides the tokens of the
  turn and its subagents and the seconds it took.

## Scenarios
A read-only source, `library`, has 20 supplier contracts:
`listContracts` gives each one's id and supplier, `readContract` its
text, about 12KB. The user has an order of 100 units open with every
supplier, all due in 10 days, and asks what cancelling each today
costs, one line per supplier.

Each contract gets there in three places, in sections of their own
among long ones that do not matter (delivery, warranty, liability,
payment…), each written from varied sentences:

- the price schedule: the unit price, and in some a discount for 100
  units or more;
- the cancellation clause: a share of the order's value, by tiers of
  notice (7, 14 or 21 days);
- in some, an amendment at the end that changes the result for this
  order: a flat fee, a minimum or a cap. It never says "cancel": it
  says withdrawal, revocation or termination of a purchase order, so a
  search for the clause misses it.

So each fee needs the contract read, not searched. The check wants the
right fee on the line of every supplier; its reason names each wrong
one. Reading all 20 in full is about 60K tokens.

The scenario is `breadth_terms`. A second one with an early
compaction was dropped after the smoke runs (Results): no model read
enough to reach it.

In each arm the model may use `agent-run` or not, write notes to a
file, or read with `rg` and `sed`: all are fair.

Arms, on claude-haiku-5-5, gpt-5.6-luna and gpt-6-luna:

- **A**: no `agent-run`.
- **B**: fresh subagents only.
- **C**: forks only (`SUBAGENT_FORK=always`).
- **D**: both, the model chooses (`SUBAGENT_FORK=choose`).

Five trials per cell for a direction, then ten on the cells a decision
rests on. The default prompt does not change (every sentence above is
behind `SUBAGENT`), so the regression tier is not run.

Decided before the runs, revised after the smoke runs and before any
counted run (2026-12-04). The smoke runs showed the work does not fill
the context, so the question is whether a subagent makes the sources
read more thoroughly. Nearly every trial fails, so the measure is the
fees wrong in a trial (0 to 20, from the check's reason), by its median
over a cell's trials:
- B, C or D stands if its median is at least 5 lower than A's on some
  model and not 3 or more higher on any.
- Of those that stand, C is kept over B if its median is at least 3
  lower on some model and not 3 higher on any; otherwise the one with
  fewer uncached tokens.
- D (the model chooses) is kept only if its median is not 3 or more
  higher than the arm kept on any model; otherwise the kept arm's mode
  is fixed.
- An arm whose models start a subagent in fewer than 3 of 10 trials is
  recorded as not taken up; its wording is not changed for another run.
- If none stands, subagents stay off and the code stays on the branch.
- The question of what compaction loses stays open: this scenario does
  not reach it.

## Risks
- Cost: a model that reads every contract itself sends tens of
  thousands of tokens on every step. Five trials per cell first.
- A fork's history holds calls to tools a subagent does not have
  (`write`, `edit`, `memory`); a provider may refuse it. The smoke run
  checks it on every model.
- A fork starts as large as the turn: one started late may compact at
  once. Counted in its own usage.
- At most 4 subagents run at once; more wait for a slot.
- The check reads a supplier's line by its name; an answer that puts
  the names in a table is read the same.

## Results
Runs: E0062-r1 to E0062-r4, in results.md; before them, smoke runs.

- A fork's history with a `write` call in it is taken by every model's
  gateway, and the fork reads the source and answers (smoke, one
  forced fork per model).
- The work did not fill the context: in every arm the models fetched
  the contracts at once and took the fees out by search over the saved
  output, reading at most the lines a search gave, with the largest
  request 3K to 51K tokens. No compaction ran, so what it loses is still not
  measured. The scenario with an early compaction was dropped before
  the runs for that reason.
- Subagents were not taken up: 0 of 15 trials in B, 2 of 15 in C, 0 of
  15 in D. The two each gave one fork the whole job, which searched as
  its parent did.
- The fees wrong per trial were set by the model, not the arm: haiku
  was right on every fee in 9 of 20 trials, gpt-5.6-luna missed most
  amendments, gpt-6-luna gave up without fees in nearly every trial.

## Decision
Rejected: no arm stands by the rules decided before the runs. B's median
is 9 higher than A's on claude-haiku-5-5, D's 5.5 higher on
gpt-5.6-luna, and C is not 5 lower on any model (E0062-r1 to r4). Each
arm is also not taken up. Subagents stay off; the code (fresh, fork,
steer, stop) stays on the branch `helper`. `breadth_terms` stays in
capability: it measures how thoroughly a model reads sources it can
search, which no model passes reliably.

What these runs leave open:
- What compaction loses on work that does fill the context: a
  scenario whose sources cannot be searched (images, scanned pages),
  or a model made to read in full.
- Whether a skill or the instructions that tell the model to use
  subagents change this; here, as in E0054, the model chose and did
  not.
- Whether the harness sentence alone moved haiku in B and gpt-5.6-luna
  in D, or five trials' noise did.
