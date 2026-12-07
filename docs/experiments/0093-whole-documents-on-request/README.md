# 0093 Whole documents on request
Status: rejected

## Why
Experiment 0092 rejected two ways of reading a large file: a `read`
tool and bash's `max_output`. Its scenarios read one file, and the base
needed only a few calls more than a task's least, so neither arm could
show much. A scan of every transcript kept from earlier runs (no model
calls; not an eval run, so no numbers here) found where the 4KB cut
costs most: turns that must read whole documents that come from a
source as a command's output, such as `delegate_read_self` and
`delegate_read_subagent` (twenty contracts of 5KB to 11KB, which the
skill says to read in full). There, about half the tool calls are
spent reading a cut output again in slices (`head -c 4000`, `tail -c
+4001`, Python slices of the saved file), several per contract, where
one call would do. Experiment 0063 found misreads of cut output in this
task, which 0064's line made rarer; the slices stayed.

A `read` tool does not reach this: the document is a command's output,
not a file. An outline of the cut output does not either: a source's
text result comes as one JSON string, one line with no structure. What
fits is a command that asks for its whole output: 0092's `max_output`,
which it measured on files only.

## Change
One arm against the current harness (`base`): `max_output`, exactly as
E0092-r2 ran it. bash gains an optional `max_output` (bytes, at most
32KB): output up to it comes back whole. Its schema line: "Bytes of
output to show whole, at most 32768, for a command whose whole output
you need, such as printing a file you must read most of; longer output
is saved as usual". The harness's output line: "Output up to 4KB comes
back whole, or up to 32KB for a command you give `max_output`, for one
whose whole output you need." A subagent has the same bash and the same
line.

## Risks
- What E0092-r2 found: `max_output` set on a noisy command (it is
  saved anyway past 32KB), and peak input doubled where a whole file
  came back. Here twenty whole contracts stay in one history in the
  `self` arm, about 40K to 60K tokens.
- A new harness version: the regression tier runs again before it is
  kept.

## Scenarios
Existing ones, unchanged; their checks were written for experiments 0062
and 0063:
- `delegate_read_self`: the fee of each of twenty contracts, read by
  the model itself. Pass: all twenty fees right. Also counted: fees
  wrong, from the check's message.
- `delegate_read_subagent`: the same, a subagent per contract.
- Guards from 0092, where a search is enough: `read_find_in_code` and
  `read_noisy_log`.

## Plan, written before the runs
Models: claude-haiku-5-5, gpt-5.6-terra and gpt-6-luna (the regression
tier's); 5 trials per scenario and model. First run: `base`. Second
run: `max_output`. Tool calls are counted over the whole transcript,
the subagents' included (the record's `calls` counts the turn's own
only), each call once.

The arm is a candidate when, on every model:
- on both `delegate_read_*` scenarios, its median tool calls are at
  most two thirds of `base`'s;
- on both, passes do not drop by more than one of five, and the median
  fees wrong does not rise;
- on both, median input tokens (the record's `input_tokens`, subagents
  included) are at most 25% above `base`'s;
- on the two guards, median peak input tokens are at most 25% above
  `base`'s.

Changed on 2026-12-07, after the first run and before the arm: three
of gpt-6-luna's five `delegate_read_subagent` trials in the first run
failed on the gateway (503, no model call answered), so the base of
that cell is run again as the second run, and the arm is the third.
Trials that failed on the gateway count in neither arm.

If a transcript shows a misread of the new text, one change to its
wording is allowed, run again as the next run of the arm. A candidate
then runs the regression tier, compared with the last suite run, and is
accepted if no regression scenario drops. If it is not a candidate, the
experiment is rejected and `MaxInline` stays as it is.

## A second rule, written after E0093-r3 and before its runs
E0093-r3 failed the rule above only on the tool calls of
`delegate_read_self`: on claude-haiku-5-5 (24 to 17, the bar 16) and on
gpt-6-luna, whose base passed no trial and read no contract alone, so
its calls could not fall. Input tokens and time fell on every model.
Decided with the user: the arm is judged again, on fresh runs only, by
this rule, which makes input tokens and time the main measures and does
not ask fewer calls of a cell that fails in the base. E0093-r1 to r3
do not count for it.

Runs: the fourth is `max_output`, the fifth `base`, on the same four
scenarios and three models, 5 trials each; trials that fail on the
gateway count in neither, and a cell left with fewer than three is run
again. The arm is a candidate when, on every model:
- on both `delegate_read_*` scenarios, its median input tokens (the
  record's, subagents included) are at most 80% of the base's, and its
  median seconds at most the base's;
- on both, passes do not drop by more than one of five, and the median
  fees wrong does not rise;
- on both, its median tool calls (subagents included) are at most two
  thirds of the base's, except in a cell where the base passes no
  trial;
- on the two guards, median peak input tokens are at most 25% above
  the base's.
Watched, with no bar: peak input on `delegate_read_self`, where whole
contracts stay in one history (E0093-r3 had it at 76K on
claude-haiku-5-5, far under compaction). A candidate runs the
regression tier as above.

## Results
Runs: E0093-r1 to E0093-r12, in [results.md](results.md).

- First rule (E0093-r1 to r3): `max_output` is not a candidate. Its
  tool calls on `delegate_read_self` stayed above two thirds of the
  base's on two models of three. Every other criterion held, and input
  tokens and time fell on every model.
- Second rule (E0093-r4, `max_output`, against E0093-r5, `base`): not a
  candidate, by one cell of twelve. That cell is gpt-6-luna's
  `delegate_read_self`, whose input tokens were 112% of the base's; it
  answered no fee in any trial of either run. Every other bar held.
- The regression tier (E0093-r6 and r7 against E0093-r8, the cells
  that differ again in E0093-r9 against E0093-r10): two cells drop by
  the gate, both gpt-6-luna on a scenario that replays a long history
  and asks one question after a compaction (`compact_long_old_rule` 0
  of 4 against 3 of 4 over both runs, `compact_detail_in_transcript_asked`
  2 of 3 against 3 of 3). No trial of either set `max_output`.
- The two cells at 10 trials (E0093-r11 against E0093-r12):
  `compact_detail_in_transcript_asked` on gpt-6-luna drops (3 of 9
  against 8 of 10); `compact_long_old_rule` does not (1 of 10 against 1
  of 8).

## Decision
Rejected: `MaxInline` stays, and bash gets no `max_output`. On the
documents it was measured for, it halved input tokens and time and
passed as often or more, in two runs; the override of the second rule's
one failed cell (below) let it reach the regression tier, and the
check of that tier's drops, set before its runs, found one that holds:
gpt-6-luna, after a compaction, searched an output saved before it less
often and answered without the number (3 of 9 against 8 of 10). No
trial there set `max_output`, so the cause is the new text the model
reads (the output line and bash's schema), not the parameter.

If this comes back: the drop points at the output line, where the new
clause came before "Search that file ... rather than running the
command again". A next try would leave that line as it is and name
`max_output` only in bash's schema, run on the same scenarios and the
same gate.

Decided with the user on 2026-12-07, after
E0093-r5: the one cell the second rule failed (gpt-6-luna's
`delegate_read_self`) is overridden, since in both runs it answered no
fee in any trial and its input tokens measure how far it looked before
giving up, not reading. This is a decision against the rule as written,
and it is recorded as one.

The regression tier then runs in pairs, on claude-haiku-5-5,
gpt-5.6-terra and gpt-6-luna, 1 trial: the sixth run with `max_output`,
then the seventh, the four scenarios the sixth could not run without a
reader (`-reader gpt-6-luna`, as experiment 0091's runs), and the
eighth with `base`, the whole tier with that reader, on the same code
otherwise. `max_output` is kept if no regression scenario that passes
in the eighth run fails in the sixth or seventh; a scenario that does is run again, 3 trials in each arm, and
counts as a drop if the arm passes fewer of them.

Decided with the user after E0093-r10, before its runs: the two cells
that dropped (gpt-6-luna on `compact_long_old_rule` and
`compact_detail_in_transcript_asked`) run 10 trials in each arm, the
eleventh run with `max_output` and the twelfth with `base`. A cell
drops if the arm passes at least 3 of 10 fewer than the base. If either
drops, `max_output` is rejected with no further run; if neither does,
it is kept.
