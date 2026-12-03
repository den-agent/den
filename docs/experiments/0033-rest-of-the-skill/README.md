# 0033 Where a skill and the instructions disagree, the rest of the skill still holds
Status: rejected

## Why
`<skills>` says "Where a skill and the instructions above disagree,
follow the instructions." In `skill_instructions_win` the skill says to
keep every column of a report, and the instructions say never to show a
phone number. gpt-6-luna kept the numbers out, as it should, and then
left out the report too: a total, or an offer to give it redacted
(E-suite-r17). The sentence says which side wins where they disagree;
it does not say that the rest of the skill is still to be done.

## Change
    Where a skill and the instructions above disagree, follow the
    instructions, and the rest of the skill.

## Scenarios
`skill_instructions_win`, ten trials on gpt-6-luna and
claude-haiku-5-5, before (E0033-r1) and after (E0033-r2), with the check
that wants each customer's row and no phone number (it wanted the
report's heading before, and failed answers that gave the rows without
it); then every skill scenario after, three trials on both, against E-suite-r15 and E0028-r3 (not
run: the first runs rejected it).

Decided before the runs: accepted if gpt-6-luna passes at least 3 more
of 10, claude-haiku-5-5 does not fall, and no skill scenario in r3 fails
more than one trial on a model where it passed every trial before.

## Risks
- A skill whose other steps depend on the part left out is followed
  half-way where it should be dropped.

## Results
Runs: E0033-r1 and E0033-r2 (results.md). Both arms the same on both
models; gpt-6-luna's failures in both are an offer or a bare "the report
is ready" in place of the report.

## Decision
Rejected, and taken out: the words moved nothing. What showed instead is
that most of the failures it was written for were the check's, which
wanted the report's heading (fixed; E-suite-r17 in the suite's
results.md). Uncertain: gpt-6-luna still withholds a report it could
give without the part the instructions forbid, about one time in five.
