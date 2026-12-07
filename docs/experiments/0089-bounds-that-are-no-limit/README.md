# 0089 Bounds that are no limit
Status: accepted

## Why
A tool's line shows a number field's range (`limit?=1..100`), so the
model gives a value the schema takes the first time. Schemas written
with zod give every integer the bounds of JavaScript's safe integers
when no range is set, and the line showed them as a range:
`ignoreCount?=1..9007199254740991`, or
`=-9007199254740991..9007199254740991` for a field that only has to be
an integer. In the catalogues of experiment 0088 they are on 20 fields
(Sentry 14, filesystem 5, Playwright 1). They say nothing a model can
use and take room on the line.

## Change
A bound at or past 2^53-1 is left out of the line: `=1..`, `=0..`, or
no range when both are. Every other range is shown as before.

## Risks
A model that read the huge maximum as "any number" now reads `=1..`;
the meaning is the same. The harness's version does not change, since
no golden file holds such a bound.

## Results
Runs: E0089-r1, in results.md, against E0088-r1 as before.

## Decision
Accepted: no cell moved for a reason the change could cause. The lines
it changes are Sentry's, and the cells that went down failed in ways
E0088-r1 showed too, or on the scenario's handlers (E0089-r1). Five
trials per cell show a direction only.
