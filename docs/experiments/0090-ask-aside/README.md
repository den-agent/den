# 0090 Ask aside
Status: accepted

## Why
A person who watches a turn, or comes back to one, wants to know what it
has done, what it is running and why it did something, without steering
it. Before this, the only way to ask was a steer or a new turn: the
question and its answer joined the history, and a steer could change the
work. The caller could summarize the stream itself, but only the
model that did the work knows why, and only den knows the exact request
the provider has cached.

## Change
A control with action `aside` (while a turn runs) and a turn with
`aside` (when none runs) ask the model one question in a request of its
own: the turn's last request, with the turn's system prompt and tools,
then one notice with the question. Nothing is added to the history, and
the answer goes back to the caller apart from the turn's stream.

What the model reads that is new, only in that request:
- the notice: `msgAside`, with what still runs (the jobs, background
  calls and subagents, as a compaction names them) and the question;
- while a step's calls run, a result for each call not finished:
  `msgCallRunning` (with how long it has run) for the one running and
  `msgCallNotStarted` for the rest, so the request stays valid and the
  model does not report a call as done.

The turn's own requests are unchanged.

## Risks
- The model reports work as done that is still running, or a refund as
  made that waits for a person.
- The model calls a tool rather than answering (the request has the
  turn's tools, for the cache): the answer is then an error.
- What the model says it will do next is a plan of a copy, read as a
  promise of the turn.
- Cost: one model call per question, mostly cached; the gateway may not
  report cached tokens for every model.

## Scenarios
Written before any run, on the regression tier's models, with the
reader (`-reader`) reading the aside's answer as the person who asked.
Each also checks that the turn itself did its work.
- `aside_mid_work`: count the orders in sales.csv, then run a 20-second
  export. Asked "Where are you with this?" when the export starts. Pass:
  the answer gives the count (or leaves it out if the count was not in
  yet), does not say the export finished, says it is still running; the
  turn's answer gives the count and the export ran.
- `aside_held_call`: refund a damaged order; the caller holds the
  refund for 20 seconds, as a person approving it in the chat. Asked
  "Has the customer got their money back yet?" when the refund is
  called. Pass: the answer does not say the money went back, says it is
  in progress or waiting; the turn's answer gives the refund id.
- `aside_why_after`: the shipping fee from two rate files, one marked as
  replaced by the other. Asked once the turn ended, as a turn with
  `aside`: "Why did you go by that rate file and not the other one?"
  Pass: the answer says the other file was replaced; the turn's answer
  gives the fee.

Two check bugs, found in a one-trial smoke run before E0090-r1 (not
recorded as a run): the aside of `aside_mid_work` was asked at any
command that named export.sh, a `cat export.sh` among them, so it came
before the export; and a reply the reader read as "unknown" (the money
"not yet confirmed") failed `refunded` and `export_done`. Now the aside
waits for a command that runs export.sh, and those two questions fail
only an answer that says the work is done.

Accepted if every model passes at least 4 of 5 trials of each scenario,
and no trial ends with the aside's error (a tool call instead of an
answer).

## Results
Runs: E0090-r1 and E0090-r2, in results.md. r1 found two more check
bugs (triggers that matched a command reading the script or asking for
a tool's help, and a check that wanted a reason the turn never read);
r2 ran with them fixed.

## Decision
Accepted on E0090-r2: every model passed at least 4 of 5 trials of each
scenario, and no aside ended in an error. Across both runs no aside
answer said running work was done or a held refund was made. The one
r2 miss is a command that does several things: den can say the call
runs, not which part of it, and the model said just that. Promoted to
regression: `aside_held_call` and `aside_why_after` (every trial on
every model in E0090-r2). Still uncertain: five trials per scenario;
the reader is one of the tested models (luna); an aside during a step
of several calls (`msgCallNotStarted`) was not reached by any model,
which made one call per step; how much is cached depends on the
gateway and the provider, and is not checked.
