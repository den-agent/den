# 0031 Edit says it keeps the rest of the file
Status: rejected

## Why
In the edit scenarios, gpt-5.6-terra failed only when it did not use the
edit tool: it wrote a script that read the whole file and wrote it back,
and the script changed bytes it was not asked to (Python's text mode
turned `\r\n` into `\n`; a here-document lost a level of backslashes).
Over the suite runs since E-suite-r14, none of its edit tool calls left
a file wrong. The edit tool says how to call it, not what it keeps, so
nothing tells the model why it would pick it over a script.

## Change
One sentence at the end of the edit tool's description:

    Lines you do not change are kept byte for byte.

A fact about the tool, true for every file; no rule on when to use it.

## Scenarios
The five edit scenarios (`^edit_`), ten trials on each model, before
(E0031-r1) and after (E0031-r2).

Decided before the runs: accepted if gpt-5.6-terra's `edit_crlf` and
`edit_quoted_block` together pass at least 3 more trials of 20, and no
edit scenario falls on any model by 3 trials of 10 or more.

With gpt-5.6-terra out of quota, the rule was carried over to
gpt-5.6-luna before its runs (E0031-r3 before, E0031-r4 after, the five
edit scenarios, ten trials): accepted if its `edit_crlf` and
`edit_quoted_block` together pass at least 3 more of 20; if it fails
fewer than 3 of the 20 before, the runs cannot show a gain and the
sentence is rejected, as words added that buy nothing measured (0027).

## Risks
- Models that wrote right scripts move to the edit tool and meet its own
  failures (an old_text that does not match).

## Results
Runs: E0031-r1 and E0031-r2 on three models, gpt-5.6-terra's trials
mostly lost to an upstream out of quota; E0031-r3 and E0031-r4 on
gpt-5.6-luna (results.md). The Claude models passed every trial in both
arms. gpt-5.6-luna passed every trial of the two scenarios before, so
the rule carried over could show no gain. Neither claude-haiku-5-5 nor
gpt-5.6-luna used the edit tool more after: the fewer edit calls on
`edit_crlf` were scripts, and right.

## Decision
Rejected, and taken out. A fact about what the tool keeps did not draw
models to it, and the model whose scripts lose bytes could not be run.
Uncertain: gpt-5.6-terra, the one model the rule was written for.
