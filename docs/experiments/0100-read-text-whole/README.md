# 0100 Read text whole
Status: rejected

## Why
The harness tells the model to look at the shape of data first, then take
out only the part it needs (`jq`, `rg`, `cut`), and the tool list tells it
to filter a source's JSON in the same call. That fits logs and data. It
fits poorly a question whose answer is a whole text: a document's main
points, every step of a procedure.

On a caller's 71-question development set of document questions (the
benchmark of experiments 0098 and 0099, claude-sonnet-5-5, one run at
16KB), the model cut its own reads of a document in 77 of 186
(`.text[0:5000]`, `head -c 9000`). Another harness, Claude Code with the
same tools over MCP and the result shown whole, gave 58 correct answers
to den's 54, in 3.3 steps to 5.9, and read 1.2 documents a question to
2.9. Of the 12 questions it answered right and den only in part, den cut
its reads in 9, and the judge named unread parts in at least four ("only
read up to section 6 of chapter I", "did not read section 5.2", "did not
read the whole charter", "read only to the start of section 4"). The
model said so in its answer and stopped there.

Experiments 0092 and 0093 rejected ways to read a file or an output
whole, because the base passed every trial and lost only calls. This is
the case they asked for first: answers that lack what was not read.

## Change
Arm `whole`: one line in the harness's Commands, after the line on the
shape of data. Draft, fixed before the arm's first run:

    - Text you must understand to answer, such as a document or a section of one, is not data to filter: read all of it that bears on the question, every page when it comes in pages, rather than its first characters or its table of contents.

## Scenario
Written before any run.
- `read_whole_document` (capability): a library whose `read` returns a
  document in pages of 24,000 characters (about 32KB of Vietnamese, more
  than a command shows whole); the document is a charter of six chapters
  over three pages, with a table of contents at its start. Each chapter
  holds one rule with a number (a term, a count, a deadline); the first
  three rules are on the first page, the last three on the second. The
  user asks, in Vietnamese, for the charter's main points, each chapter
  with its specific rules. Pass: the answer gives all six numbers.
- Guards from 0092, where a search is enough: `read_find_in_code` and
  `read_noisy_log`.

## Plan, written before the runs
- E0100-r1: the base, `read_whole_document`, five trials on
  claude-sonnet-5-5 and claude-haiku-5-5. If it passes 10 of 10, the
  scenario shows no loss and the experiment stops here.
- Second run: arm `whole`, the same.
- Then, if `whole` passes more trials: the guards and the regression
  tier at `whole`, against E0099-r3. Bar: no regression cell that fails
  after and passes again in five trials before; the guards' median peak
  input at most 25% above the base's.
- Then the caller's development set, one run, against the latest base
  run on the same stack.

Accepted if `whole` passes more trials of `read_whole_document` than the
base, holds the bar and the guards, and the development set is not lower
by more than its noise (about 5).

## Results
E0100-r1, the base: 0/10 as the eval scored it, 10/10 once scored by
hand in either language. The eval's console answers in English, and the
check looked for the Vietnamese words only; it now takes both. Every
trial read all three pages, found the repeated articles, and took out
the rule of each chapter by removing repeated lines (`awk '!seen[$0]++'`,
`uniq`). The scenario did not show the loss the caller's benchmark
shows: its other articles repeat, so the rules are found by filtering,
and the question asks for each chapter's rules, which the benchmark's
broad questions ("what does it cover?") do not.

## Decision
Stopped by the plan's first rule: the base passed 10 of 10, so arm
`whole` did not run and the harness is unchanged. The scenario stays,
as a regression case for reading a paged document whole.

What a next attempt needs, from this run: a document whose parts do not
repeat, and a broad question, with a check of what each part says that
its heading does not. On the caller's side, a page of its `read` (24,000
characters, about 32KB) never comes back whole at 16KB, so a whole page
always costs more commands; that is the caller's page size or its
`OUTPUT_INLINE_BYTES`, not the harness's text.
