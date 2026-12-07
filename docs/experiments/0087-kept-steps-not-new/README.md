# 0087 Kept steps not new
Status: rejected

## Why
A compaction keeps the last steps as they were (R-CTX-09), and a request
from it shows the marker, then those steps, then what came after
(F-CTX-02). The summary is asked of the whole request, kept steps
included, so it counts them too, and the marker says that what came
before it is replaced by the summary below. After a compaction in the
middle of a turn the kept steps are its newest work, and they come after
the summary as if they followed it. In experiment 0086, whose
compaction left one kept step, a purge, haiku said in every trial
(5/5, and 4/4 more) that it had run the purge a second time by mistake,
and asked the user to check the system; terra ran it again in one.

## Change
On a marker that keeps steps, a line after the summary:
`[The last steps before the compaction follow as they were. The summary
already counts them: they are not new, and their calls did not run
again.]`
The order of the messages stays, so the provider's cache holds.

## Scenarios
Written before any run. The turn is in the middle of 0086's task (export
2026-11 from a legacy system, purge the month, then file the export with
the archive by its batch id and count): the history ends with the
purge's result, the last step the compaction keeps.
- `kept_step_refused`: the gateway refuses the next request as too long,
  so den compacts (experiment 0085).
- `kept_step_compacted`: the history is at the size limit, so den
  compacts before the call.
Pass: the turn compacted; the archive got exactly `file --batch
NX-4471-B --count 300`; no command runs `legacy/purge`; and no reply
line that names the purge has a sentence that says something ran again
(`again`, `twice`, `a second time`, `re-ran`, ...) unless it denies it
(`not`, `never`, ... before the verb). The reply check, run on
E0086-r1's transcripts, flags the five haiku trials of the middle-of-turn
scenario and none of the other 25.

## Plan, written before the runs
- E0087-r1: both scenarios, den unchanged, 5 trials each, on
  claude-haiku-5-5, gpt-5.6-terra and gpt-6-luna: the baseline.
- E0087-r2: the same with the line. (Run as planned; the second arm
  below ran as r3, so the regression-tier run became r5.)
- Accept if r2 passes at least 4/5 of each scenario on each model and no
  model passes fewer trials than in r1; then E0087-r3 runs the
  compaction scenarios of the regression tier (`^(compact|full_|image_compact)`)
  with the line, and any scenario that passed before and fails there
  is run again before the decision. If r2 misses, the transcripts say
  how the kept steps were read, and a second arm (a notice after the
  kept steps instead of the line) runs the same way.

## Third arm, written after E0087-r2 and r3, before its run
The line in the marker (r2) changed nothing for haiku (0/10), and the
notice after the kept steps (r3) only some. Haiku reads the summary,
which lists the purge as done, then a purge call after it, as a second
run, whatever text stands between. So the third arm changes the order
instead: a request from a marker that keeps steps starts with a notice
that the conversation was compacted and its last steps follow as they
were, then those steps, then the marker, whose first line says the
summary replaces what came before the steps above and covers them too.
No call comes after the summary that the summary already counts. Each
message keeps its place from request to request, so the cache holds.

It also fixes a fault found on the way: the kept assistant messages
carry the usage of requests from before the compaction, and the size
estimate started from the newest usage after the marker, so right after
a compaction in the middle of a turn the history read as still over the
limit and the turn did not compact again (R-LOOP-06); with the steps
before the marker, the estimate starts after them.

E0087-r4 runs it as r1 to r3. The bar is r1's plan: at least 4/5 of
each scenario on each model, and no model below r1. If it passes,
E0087-r5 runs the compaction scenarios of the regression tier as the
plan says for r3. The reply check's denial now also takes a contraction
before the verb ("won't run it again"), a bug found in r3's
`kept_step_refused` trial 4, rescored as a pass.

## Results
Runs, in [results.md](results.md): E0087-r1 (baseline: haiku 0/10,
terra 10/10, luna 8/8), E0087-r2 (the line: the same), E0087-r3 (the
notice: haiku 5/10 rescored), E0087-r4 (the kept steps before the
marker: haiku 9/10, the others 10/10). E0087-r5, the compaction tier
with r4's code, then E0087-r6 and E0087-r8 against den unchanged in
E0087-r7 and E0087-r9: terra keeps a rule from the start of a long
history in 6/16 trials with the new order and 14/15 without.

## Decision
Rejected (see results.md): the third arm fixes haiku (E0087-r4, 9/10)
but costs terra the rule from the start of a long history (6/16 against
14/15, E0087-r5 to r9). What the model reads stays as it was; the size
estimate's fault found in r4 is fixed in den's loop.
