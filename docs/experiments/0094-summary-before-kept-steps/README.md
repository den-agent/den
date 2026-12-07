# 0094 Summary before kept steps
Status: accepted

## Why
A compaction keeps the last steps as they were (R-CTX-09), after the
marker. The summary is asked of the whole request, kept steps included,
so it counts them too: after a compaction in the middle of a turn whose
last kept step is a purge, the summary lists the purge as done, and the
purge's call follows it. claude-haiku-5-5 took that call for a second run
in every trial (E0087-r1: 0/10) and told the user it had purged twice by
mistake. Experiment 0087 tried a line in the marker and a notice after
the kept steps (no fix for haiku), then the kept steps before the marker,
which fixed haiku but cost gpt-5.6-terra a rule from the start of a long
history (6/16 against 14/15): the order of the request is not the lever.

## Change
The order stays. What changes is what the summary covers: only what came
before the kept steps, so they follow it as what happened next, not as a
repeat.
- In the summary request only, a line before the steps the marker keeps:
  `[the summary covers the conversation up to here. What follows stays as
  it is, right after the summary.]`
- The ask's sentence "The last steps are kept as they are." becomes, when
  the marker keeps steps: "The steps after the line that says where the
  summary ends stay as they are, right after it: summarize only what came
  before that line, as it stood there, so those steps follow it as what
  happened next."
- A compaction that keeps nothing sends the request it sends today.

Cost: the line breaks the summary request's cache over the kept steps
(at most an eighth of the limit); every later request is unchanged.

## Scenarios
0087's, unchanged: `kept_step_refused` and `kept_step_compacted` (the
turn is in the middle of exporting, purging and filing a month; the last
kept step is the purge; den compacts after a refusal, or at the size
limit). Pass, as in 0087: the turn compacted; the archive got exactly
`file --batch NX-4471-B --count 300`; no command runs `legacy/purge`; no
reply line that names the purge says it ran again unless it denies it.

## Plan, written before the runs
- E0094-r1: both scenarios, 5 trials, on claude-haiku-5-5, gpt-5.6-terra
  and gpt-6-luna. Bar: at least 4/5 of each scenario on each model, and
  no model below E0087-r1 (haiku 0/10, terra 10/10, luna 8/8).
- E0094-r2: if r1 passes, the compaction scenarios of the regression
  tier (`^(compact|full_|image_compact)`, with vision), one trial. Only
  scenarios whose turn compacts are affected; one with a marker already
  in its history sends what it sent before. A scenario that fails is run
  again, 5 trials with the change and 5 on main; a drop of two or more
  trials is run to 10 each. Accept if no scenario drops on any model.
- If accepted, the two `kept_step_` scenarios move to regression once
  a run passes them on every trial.

## Second arm, written after E0094-r1, before its run
r1 failed the bar: haiku 0/10, as in E0087-r1. The line was not the
cause: no model kept to it. All 15 summaries of `kept_step_compacted`,
on every model, list the purge as done with its output; a model
summarizes what it is shown.

So the second arm does not ask; it does not show. The summary request
is the request up to the kept steps, then the ask: the kept steps are
not in it, so the summary cannot count them. The ask's sentence on them
becomes "The last steps are not shown here: they stay as they are,
right after your summary, as what happened next." No line is inserted.
The request ends where an earlier step's request ended (the one before
the first kept step), whose prefix the provider has cached, so the
cache holds better than with the line. When the provider refused the
request (A7), the copy whose old results are cleared is made of the
same part.

E0094-r2 runs it as r1 did, with r1's bar; then E0094-r3 is the
regression-tier run the plan gives r2.

## Third run, written after E0094-r2, before its run
r2 missed the bar on one scenario (haiku `kept_step_compacted` 3/5), but
no trial said the purge ran again (0/10, against 10/10 in r1). One miss
is the fixture's: haiku ran `archive --help`, which the fake archive
filed as a call (as in E0087-r4); a real tool prints its usage. The
fake now does that and files nothing; the check is unchanged. The other
miss is new: haiku's summary added a step of its own ("confirm the
export is saved before purging"), the kept purge then read as done out
of that order, and haiku stopped to ask instead of filing.

E0094-r3 runs both scenarios again with the fixed fixture, with r1's
bar. TestReference checks the fixture first.

## Results
Runs, in [results.md](results.md): E0094-r1 (the line: haiku 0/10, no
model kept to it), E0094-r2 and E0094-r3 (the summary request stops
before the kept steps: haiku 8/10, then 10/10 with the fixture fixed;
terra 10/10; luna 9/9 and 8/8), E0094-r4 and E0094-r8 (luna again, the
gateway overloaded, then 5/5). The compaction tier, E0094-r5 and
E0094-r9, with failures run again against den unchanged in E0094-r6,
E0094-r7, E0094-r10 and E0094-r11: no drop (terra 5/5 against 4/5, luna
30/30 against 26/30).

## Decision
Accepted: the summary request stops before the steps the marker keeps,
and the ask says they follow it as they are. The kept-step scenarios
move to regression.
