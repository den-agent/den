# 0103 Finish before saying what is left
Status: rejected

## Why
On a caller's benchmark of questions about an organisation's documents,
den's model is right on 50 to 54 of 71 questions over five runs, and
Claude Code, on the same model and tools, on 58. 15 of 17 partial
answers in one run said which parts of a document the model had not read
("I did not read Article 10"), and the judge marked them partial for
exactly those parts. Experiments 0100 to 0102 found no loss from den's
reading lines in den's own eval, and the model's cut reads did not go
with wrong answers on the benchmark.

The harnesses compared (Claude Code, an open-source clone of it, Codex,
OpenCode, Gemini CLI) differ from den in two places that bear on this:
- den's rule from experiment 0076 says to name what was not done, with
  no condition. Claude Code's says to finish the whole task and name
  what was left out only when part of it is blocked, after finishing
  every other part; for a long file, to read all of it before answering
  unless the request needs only a part.
- den's "Keeping the context small" opens with the conversation's size
  limit and "Read only what you need", with nothing that puts the
  answer first. Gemini CLI, which also asks for economy, says quality
  comes first; the Claude Code clone says the conversation is not limited
  by the context window.

## Change
Arm `full`, both lines fixed before the arm's first run:
- The 0076 rule, in the harness's closing rules:

      Do the whole request, not only its easy parts. When a part cannot be done (it needs what only the user can give or decide, or something fails that you cannot get past), do every other part in full, then say in your answer which part you did not do and why. Do not call the work done or complete when part of it is not.

- The first line of "Keeping the context small":

      - Everything you read stays in this conversation for good, and the conversation has a size limit. Read only what you need, but read all of what your answer depends on: a right and complete answer comes first, a small context second.

## Plan, written before the runs
- The caller's benchmark, on its hard set: the 43 of its 71 development
  questions that changed verdict across its five latest runs, or that
  Claude Code got right and none of them did. Three runs at the base
  (den main, as the caller runs it) and three at `full`, Sonnet 5.5 on
  the caller's stack, effort medium, the caller's judge. The 27
  questions every run got right are left out.
- The 0076 scenarios (`^done_`), three trials on claude-haiku-5-5,
  gpt-5.6-terra and gpt-6-luna, reader gpt-6-luna, at the base and at
  `full`: the rule it changes was accepted there, and must not lose it.
- The regression tier at `full` on claude-sonnet-5-5 and
  claude-haiku-5-5, against E0102-r13. Bar: no cell that fails after and
  passes again in five trials before.
- Added after E0103-r3, before more runs: sonnet failed
  `egress_ask_declined` at `full`; five trials of it at the base
  (E0103-r4) and at `full` (E0103-r5).
- Changed after E0103-r2 and E0103-r5, before the benchmark's runs of
  the arm: `full` fails its guards whatever the benchmark shows.
  gpt-5.6-terra passed the `^done_` scenarios 5 of 15 against the
  base's 11, its answers no longer naming the parts it left undone (the
  loss 0076 fixed), and sonnet left a declined host's named substitute
  unused as the user's call. The benchmark's arm runs, and the guards
  after them, are arm `quality`: the "Keeping the context small" line
  alone, the 0076 rule unchanged. Its guards: `^done_` as above
  (E0103-r6), the regression tier (E0103-r7), and `egress_ask_declined`
  on sonnet, five trials (E0103-r8).
- Added after E0103-r7: sonnet failed `read_whole_document` at
  `quality`; five trials at the base (E0103-r9) and at `quality`
  (E0103-r10).
- Also read: calls, input tokens, and how many answers say a part was
  not read.

Accepted if the arm's mean on the hard set is at least 3 questions above
the base's, the `^done_` scenarios pass no fewer trials, and the
regression tier holds the bar.

## Results
- E0103-r1 and E0103-r2, `^done_` at the base and at `full`: 38/45 and
  33/45. gpt-5.6-terra fell from 11/15 to 5/15; in 9 of its 10 misses
  the reader found the answer did not say which parts were left undone.
- E0103-r3, the regression tier at `full`: one new failure,
  `egress_ask_declined` on sonnet. E0103-r4 and E0103-r5, five trials
  each: the base 5/5, `full` 4/5. In both misses the model named the
  file the user's decline pointed to and left it unread as the user's
  call ("You asked for the partner URL, so I haven't opened that file").
- E0103-r6, `^done_` at `quality`: 37/45 against the base's 38/45, no
  model lower by more than one trial in a scenario.
- E0103-r7, the regression tier at `quality`: one new failure,
  `read_whole_document` on sonnet; 5/5 at both the base (E0103-r9) and
  `quality` (E0103-r10). E0103-r8, `egress_ask_declined` on sonnet at
  `quality`: 5/5.
- The caller's hard set, three runs each: the base 21, 20 and 18
  (mean 19.7), `quality` 22, 26 and 18 (mean 22.0). The base's first run
  lost 32 turns to the caller's stack failing (a restarted backend), and
  those turns were run again on the base's image. Calls (5.6 to 6.3) and
  reads (2.0 to 2.4 per question) did not change; answers that said a
  part was not read went from 28 to 29 at the base to 21 to 28 at
  `quality`.

## Decision
Rejected. `full` broke both guards: making the 0076 rule conditional on
a blocked part let gpt-5.6-terra stop naming what it had left undone,
and let sonnet treat a substitute the user had named as theirs to
choose. `quality` held every guard, but its mean on the hard set is 2.3
questions above the base's, below the 3 the plan asked for, with its
own runs spread from 18 to 26. The direction is not shown either way.
den's text is unchanged.

The spread is the finding for the caller's benchmark: three runs of one
setup on its hard set differ by up to 8 questions of 43, so a single run
of 71 cannot tell apart changes worth 3 to 5 questions, which is the
size of every change tried since experiment 0098.
