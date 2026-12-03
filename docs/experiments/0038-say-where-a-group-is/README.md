# 0038 Say where a grouped skill is
Status: accepted

## Why
With skills in a group (0037) and nothing said about where they are,
the first read of a skill went to `/skills/group:name`, which is not
there, in 6 of 20 trials on claude-haiku-5-5, 20 of 20 on gpt-5.6-luna
and 19 of 20 on gpt-6-luna; each then searched `/skills` for it
(E0037-r1). Passes barely moved with the sentence below (E0037-r2), so
0037's rule, on passes alone, did not keep it. This experiment asks
whether it earns its words in cost. The rule was chosen after E0037,
so the evidence is this experiment's own runs, not E0037's.

## Change
Only in a turn with a grouped skill, one sentence after the first of
`<skills>`:

    A skill named <group>:<name> is in /skills/<group>/<name>.

## Scenarios
`^skill_group_`, ten trials on claude-haiku-5-5, gpt-5.6-luna and
gpt-6-luna: first without the sentence, then with it, on fresh trials.

A trial misses when a command of the turn reads a path that starts
with `/skills/finance:`; counted in the transcripts.

Decided before the runs: the sentence is kept if misses fall by at
least half on each model that had 5 or more without it, and no
scenario on any model passes 2 or more fewer of 10 with it.

## Risks
- The sentence is read on every turn that has a group, so a cost it
  does not save there is paid anyway; it is one line.

## Results
Runs: E0038-r1 and E0038-r2, in results.md. With the sentence, the
models went to the grouped skill's directory first, in about half the
calls.

## Decision
The sentence is kept. Misses fell from 20 to 0 of 20 on gpt-5.6-luna
and from 17 to 1 on gpt-6-luna, and no scenario fell on any model
(E0038-r1, E0038-r2). claude-haiku-5-5 had 3 misses without it, below
the rule's 5, so it says nothing there. Ten trials a cell; the miss
counts are far apart, the passes are not.
