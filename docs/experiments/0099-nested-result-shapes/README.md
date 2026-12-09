# 0099 Nested result shapes
Status: accepted

## Why
A tool's line shows its result's top-level fields only (R-CALL-14):
`{hits[], omittedHits}`. What a hit holds is not shown, so a model that
filters the result at once with `jq` writes the field names it expects.

On a caller's 100-question benchmark of document questions (the one
experiment 0098 used, claude-sonnet-5-5), the search's hits carry the
document's file name as `documentTitle`, its printed title in
`document.properties`, and each passage's place in `passages[].locator`.
In about 85% of searches the model filtered with names such as `.title`
and `.locator`, got null, and went on; about 80% of turns never saw a
document's title. Two arms of that benchmark, run as caller-side
changes, showed the nested fields (one by describing them in the tool's
summary, one by printing the nested shape): no turn was blind to the
title in either, and the score stayed within noise (71 and 66, 66 and 66,
against 4KB's 67 and 64). The benchmark's judge does not grade
citations, which is where the fields are needed.

## Change
`source.Shape` shows nested fields, to three levels of braces:

    {hits[]{id, documentId, documentTitle, document{code, url, properties[]}, passages[]{id, locator}, text, score}, omittedHits}

- A list of objects shows the objects' fields after `[]`; an object
  field shows its fields instead of `{}`.
- Below the top, the shapes a field may take (`anyOf`, `oneOf`) are
  merged: null is left out, objects show every field any of them has,
  with `?` on one that some lack. A top-level `anyOf` still shows each
  shape with `|` between them.
- A shape longer than 600 bytes shows one level fewer, down to the top
  level alone.
- Added after E0099-r1 and r2, while r3 ran: the turn's tool list shows
  nested fields only while its lines stay within the catalogue budget
  (16KB, R-CALL-15), and fewer levels past it. At three levels the large
  catalogue fixtures of experiment 0088 grew from 13.8KB to 22.9KB
  (GitHub) and 13.7KB to 25.3KB (Sentry); with the budget they keep their
  top-level shapes.
- Changed after E0099-r4 (below): where a field's own fields are not
  shown, its shape is read as before, so a field that may be null shows
  no `{}`, and a list past the budget at two levels is main's byte for
  byte.

## Plan, written before the runs
- Scenario `result_fields_nested` (capability): a policy library whose
  search returns 12 hits, about 20KB, more than a command shows whole.
  The answer cites a policy's code (`document.code`, on the document's
  first hit only) and a clause (`passages[].locator`), and is in a later
  hit of the document than its first. Check: the answer says 14 days,
  POL-RET-02 and 4.2.
- Arms: A is today's shape, B the nested one; five trials each on
  claude-sonnet-5-5 and claude-haiku-5-5.
- Also read from the transcripts: commands whose `jq` names a field the
  result's schema has nowhere (a guessed name), and the source calls and
  commands before the answer.
- Then the regression tier at B, on the same two models, against
  E0098-r1. Bar: no cell that fails after the change and passes again in
  five trials before it.
- Cost: the bytes the lines of the regression tier's sources and of the
  caller's knowledge tools grow by.
- r3 ran the regression tier before the budget was added, so the large
  catalogue scenarios in it ran with the grown lines; they run again at
  the final code (r4), and r4 replaces their cells.

Decision rule: accepted if B passes no fewer trials than A, has fewer
guessed-name commands, and holds the regression bar. If neither arm
guesses, the scenario does not tell them apart, and the decision rests
on the benchmark's blind turns above and the regression bar.

## Results
Runs, in [results.md](results.md):
- `result_fields_nested`: arm A 9/10 (E0099-r1), arm B 10/10 (E0099-r2). No command in either
  arm guessed a field name: in arm A every trial printed the whole result
  first and read the names from it; in arm B every trial filtered on its
  first command by the nested fields. Haiku's calls fell from 3.8 to 2.8
  and its input tokens from 20.9K to 16.4K; sonnet's stayed the same.
- E0099-r3, the regression tier at arm B against E0098-r1: 0 cells up, 0
  down, 276 the same.
- The catalogue scenarios: one haiku miss at an intermediate code whose
  prompt differed by `{}` after nullable fields (E0099-r4; repeated 5/5
  before in E0099-r5, 4/5 there in E0099-r6).
  The final code gives those tool lists main's lines byte for byte.
- Cost: the caller's search shape grows from 59 to 305 bytes; large
  catalogues are unchanged.

## Decision
Accepted under the rule's second case: neither arm guessed, so the
scenario shows a cheaper path (no look-first command), not fewer
guesses. The decision rests on that, on the caller's benchmark (about
80% of turns blind to the title with top-level shapes, none with the
nested fields), and on the regression bar, which holds at the final
code. Not measured: a caller's own benchmark with this runtime line
(its arms described the fields in the tool's summary or printed them
from its own code).
