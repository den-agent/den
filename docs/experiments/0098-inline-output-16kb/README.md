# 0098 Inline output up to 16KB
Status: accepted

## Why
The model sees a command's output whole up to `MaxInline`, 4KB until now;
longer output goes to a file and the model sees its start and end. No
experiment chose 4KB.

A caller's document source returns a document in pages of 24,000
characters, about 30KB of Vietnamese text in UTF-8, so no page fits in
4KB. The model then cuts what it reads (`head -c`, `.text[0:N]`) or reads
the saved file in more commands. On that caller's 100-question benchmark,
judged by a model against the caller's expected answers, through
Anthropic's API on claude-sonnet-5-5:

| Inline | Runs | Correct | Steps | Input tokens |
|---|---|---|---|---|
| 48KB (an operator setting, not merged) | 4 | 74, 79, 79, 78 | 5.1 | 96K |
| 4KB | 2 | 67, 64 | 8.4 | 141K |

Those runs also differ in the `<tools>` line of experiment 0097, which
the 4KB runs have; the arms below have it in every run.

## Change
- `MaxInline` defaults to 16KB.
- `OUTPUT_INLINE_BYTES` sets it for a runtime.
- The `saved-output` e2e case prints 10,000 lines, so its output is
  still saved.

What the model reads changes in one line of the harness ("Output up to
16KB comes back whole"), and in every output between 4KB and 16KB, which
now comes whole instead of as a file.

## Plan, written before the runs
- The caller's benchmark at 16KB and at 32KB, two runs each, on the same
  stack as the 4KB runs above. The arm with the higher mean of correct
  answers is the candidate; a tie goes to the smaller.
- Changed after the first 16KB run, before any 32KB run, to cut the
  benchmark's cost: one run at 16KB; 32KB only if 16KB falls outside the
  4KB-to-48KB runs' noise (two runs of one setup differ by about 5).
- E0098-r1: the regression tier at the candidate, on claude-sonnet-5-5
  and claude-haiku-5-5, against E0097-r3 (4KB, the same code otherwise).
  Bar: no cell that fails after the change and passes again in five
  trials before it.
- Also read from the regression runs: input tokens per trial, since a
  scenario whose output now comes whole keeps it in every later request.

## Results
Runs, in [results.md](results.md):
- The caller's benchmark at 16KB: 74 correct, 5.8 steps and 105K input
  tokens a question, against 4KB's 67 and 64 (8.4 steps, 141K) and
  48KB's 74 to 79 (5.1 steps, 96K). 16KB is within the 48KB runs' noise,
  so 32KB was not run.
- E0098-r1, the regression tier at 16KB, against E0097-r3 at 4KB: two
  cells up, none down. Input tokens a trial fell from 21.3K to 20.3K;
  uncached tokens rose from 5.4K to 6.4K, the output that now comes
  whole.

## Decision
Accepted: `MaxInline` defaults to 16KB, and `OUTPUT_INLINE_BYTES` sets
it. The benchmark is one caller's, with one model, and its 16KB arm one
run; a runtime whose commands print more noise than documents can set it
lower.
