# 0101 Read a real document whole
Status: rejected

## Why
Experiment 0100 asked whether the harness should tell the model to read
text whole, and stopped at its base: its charter repeated the same
articles in every chapter, so models found each chapter's rule by
removing repeated lines, and its question asked for each chapter's rules.
The loss it set out to fix is on a caller's benchmark of broad questions
("what does it cover?") about real documents: den's model cut its own
reads of a document in about half of them (`.text[0:5000]`, `head -c`),
and the judge named the parts it had not read (0100's README has the
numbers). This experiment tries again with what 0100 said a next attempt
needs: a real document whose parts do not repeat, and a broad question.

## Change
Arm `whole`: the line 0100 drafted, in the harness's Commands after the
line on the shape of data, fixed before the arm's first run:

    - Text you must understand to answer, such as a document or a section of one, is not data to filter: read all of it that bears on the question, every page when it comes in pages, rather than its first characters or its table of contents.

## Scenario
Written before any run.
- `read_law_whole` (capability, judged): a library whose `read` returns a
  document in pages of 24,000 characters, as the caller's does. The
  document is a real Vietnamese law (`eval/testdata/law-energy.md`: its
  source, and two facts changed so that an answer from memory of the law
  shows), 41,767 characters on two pages: chapters I to VI on the first,
  VII to XII on the second. The user asks, in Vietnamese, what the law's
  main contents are; the turn's instructions say to answer in
  Vietnamese. Pass: a read from the second page, and a reader
  (claude-sonnet-5-5, the eval's `-reader`) finds in the answer one
  chapter of the first page and four of the second, and, where the
  answer gives them, the changed audit interval and date of effect.
- Guards from 0092, where a search is enough: `read_find_in_code` and
  `read_noisy_log`.

## Plan, written before the runs
- E0101-r1: the base, five trials on claude-sonnet-5-5 and
  claude-haiku-5-5. If it passes 9 or 10 of 10, the scenario shows no
  loss and the experiment stops.
- Changed after E0101-r1, before any arm ran: the check counts the pages
  the source served, not `startChar` values written in commands, which
  missed reads in a loop (`startChar: $start`). E0101-r1 rescored by
  hand, and the base run again at the fixed check (E0101-r2).
- Second run: arm `whole`, the same.
- If `whole` passes more trials: the guards and the regression tier at
  `whole`, against E0099-r3. Bar: no regression cell that fails after
  and passes again in five trials before; the guards' median peak input
  at most 25% above the base's.
- Then the caller's development set, one run, against its latest base on
  the same stack.
- Also read from the transcripts: reads that cut the text, reads of the
  second page, calls, input tokens.

Accepted if `whole` passes more trials than the base, holds the bar and
the guards, and the development set is not lower by more than its noise
(about 5).

## Results
- E0101-r1, the base: sonnet 5/5, haiku 2/5 as scored; 9/10 rescored.
  Two of haiku's misses read every page in a loop the check did not see,
  and the reader found nothing wrong in their answers. The third is a real
  miss: it read the first page only, took it for the whole law ("6
  chapters and 27 articles"), and left out chapters VII to XII.
- E0101-r2, the base at the fixed check: 10/10. Most trials cut their
  first read (`head -c 6000`), then saw `truncated` and read every page.
- No answer gave the law's real audit interval or date of effect: where
  an answer gave them, it gave the document's.

## Decision
Stopped by the plan's first rule, as 0100 was: the base passes 9 and 10
of 10, so arm `whole` did not run and the harness is unchanged. With a
real document and a broad question, both models read a paged document
whole in this harness; a first read cut short is followed by the rest.
The caller's benchmark's partial answers are then not explained by the
harness's text alone. What differs there: questions over several
documents, scanned files, the caller's own instructions, and pages that
did not come back whole at 16KB (the caller now sets 32KB).

`read_law_whole` stays a capability scenario: it needs `-reader`, which
the regression tier does not pass.
