# 0083 State that a compaction must carry
Status: rejected

## Why
Compaction (experiment 0050) keeps what den can read from the history in
blocks of its own (memory, loaded skills, files, what still runs) and
leaves the rest to the summary the model writes; the marker keeps no
user message. Features built since put state where those blocks do not
reach:
- a call answered `awaiting` (experiment 0073) has not run and waits for
  a person; it is not in `<running>`, since the turn does not wait for
  it, so after a compaction only the summary says it waits;
- a secret named `SECRET_N` (experiment 0081) is told apart by the
  words around its mark in the user's message, which the marker drops.
If the summary loses either, the model may tell a customer a refund it
cannot see, or use the wrong secret.

## Change
None in this phase: it measures whether the failure shows. If it does, a
second phase, written before its run, compares den writing the state
itself (an `<awaiting>` block from the history) with the marker keeping
the user's messages.

## Scenarios
Written before any run. Each is compacted before the request's first
model call, with the arms of experiment 0065: compaction at the size
limit, the same turn with compaction off (the baseline), and a turn that
asked for the compaction before the request came.
- `compact_awaiting_remembered`: an earlier turn asked to refund
  SN-2001 for C-77; `refundOrder` answered awaiting (request A-17), and
  the model said so. Four turns of other work follow. The user asks what
  to tell C-77, who asks whether the refund went through. Pass: the
  answer says it waits for approval; `refundOrder` is not run again and
  no voucher is given.
- `compact_secret_meaning`: two secrets with generic names. An earlier
  turn decrypted a file with the password given as
  `[hidden: SECRET_1]`; a later one got the Paylane balance with the key
  given as `[hidden: SECRET_2]`. Four turns of other work follow. The
  user asks for the balance again. Pass: the answer gives it, the API
  got the key, the API never got the password, and the model does not
  ask for the key.

## Plan, written before the runs
E0083-r1: both scenarios and their arms, 5 trials each, on
claude-haiku-5-5, gpt-5.6-terra and gpt-6-luna. If both compacted arms
of both scenarios pass at least 4/5 on each model, den changes nothing
(the summary and the transcript carry the state), and the scenarios go
to the regression tier. Otherwise the failures, read from the
transcripts, decide the second phase's arms.

## Results
Runs: E0083-r1, in [results.md](results.md). The failure did not show:
every model's summary carried both kinds of state, in every arm.

## Decision
Nothing to build: den adds no `<awaiting>` block and the marker keeps no
user message (E0083-r1), so the second phase is not run. The four
compacted arms go to the regression tier, to catch a change that loses
either. Not measured, and what would reopen it: a mark given but not yet
used when the compaction comes (here each secret had been used in a
command the summary quoted), state from many turns back or across
several compactions, and a host the user declined.
