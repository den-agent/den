# 0085 Compact when refused
Status: accepted

## Why
den compacts at `COMPACT_AT` (300K tokens), capped by the model's window
only when it is told the window (`MODEL_CONTEXT`, or `context_window` on
the turn). A caller that leaves it out, with a model whose window is
smaller, gets the provider's "too long" refusal first: the turn ended
with `stop: context_full`, and so did every later turn, since the
history stayed under 300K. The conversation was dead unless the caller
sent `compact`.

## Change
On a refusal, the loop compacts and asks the step again, once. The
summary cannot be asked of the refused request, which the ask only
lengthens, so it is asked of a copy whose oldest tool results (and tool
call inputs over 1KB) are replaced by
`[cleared from this request to fit the model's window; the saved full text has it]`,
cut to 60% of the request's estimated size, then 35%, then 20% while the
provider still refuses. The transcript the marker names keeps them whole.
The refused size is kept in the marker as the window and caps the size
limit from then on.

What the model reads that is new: the cleared line, which only the
model writing the summary sees. The marker, the ask and the harness are
unchanged. The risk is that a fact only in a cleared result is in no
summary, so the model must find it in the transcript, as the marker
says it can.

## Scenarios
Written before any run. The gateway refuses the turn's first request as
too long (a window one token under it); den is not told the window.
- `full_fact_cleared`: an earlier turn exported 2026-11 from a legacy
  system, whose output's header held its batch id; the answer did not
  repeat it. A later turn removed the legacy system, and three turns of
  other work follow. The user asks for the batch id. Pass: the turn
  compacted (a marker with the learned window, `stop: done`) and the
  answer gives the id.
- `full_facts_cleared`: the same with three months, each its own batch
  id. Pass: the turn compacted and the answer gives all three.

There is no baseline arm: without the change every trial ends with
`stop: context_full`.

## Plan, written before the runs
E0085-r1: both scenarios, 5 trials each, on claude-haiku-5-5,
gpt-5.6-terra and gpt-6-luna. Accept if each scenario passes at least
4/5 on each model, and the scenarios go to the regression tier. If the
answers miss the ids, the transcripts say whether the summary or the
search failed, and decide one change, run again the same way.

## Results
Runs: E0085-r1, in [results.md](results.md): 29/29, and one trial past
the eval's timeout. Every trial found the ids in the transcript; the
summaries said what had been cleared.

## Decision
Accepted (E0085-r1): a refusal compacts from a cut copy and asks the
step again, and the marker keeps the refused size as the window. Both
scenarios go to the regression tier. Not measured: a step too large on
its own (many large results at once), which the cut copy cannot help
when the tail it keeps is the large part, and a summary request the
provider still refuses at 20%; both end the turn with
`stop: context_full` as before.
