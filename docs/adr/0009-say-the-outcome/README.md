# 0009 Say a call's outcome when its result does not
Status: accepted

## Why
Through the server a source's tool is a command, and a call that returns
nothing read as `[exit code 0]` alone, whether the API had answered 204
(done) or 202 (accepted, not finished). The model could not tell them
apart, so whatever it chose was wrong in one of the two: claude-opus-5-5,
claude-sonnet-5-5 and gpt-6-luna doubted a finished cancel, gpt-5.6-terra,
gpt-5.6-luna and claude-haiku-4-5 called a queued one done, and the GPT
models often ran the cancel a second time to see more (D0009-r3).

ADR 0008 had fixed the doubt in the loop by telling the model the call
succeeded. That told it what to conclude, and its check rewarded the
conclusion, so it could not show whether the model read the outcome.

## Change
- `source.Source.Call` returns a `source.Result`: the JSON and `Pending`,
  for a call the source accepted but has not finished. `source.HTTP` sets
  it on a 202. It is the one outcome every kind of source can have (an MCP
  task that is still working is another), and it changes what the model
  should tell the user.
- The broker passes it on (`Agent-Pending: true`), and agent-tool writes a
  note on stderr: `accepted, not finished yet` for a pending call, `ok`
  for one that returns nothing. stdout stays JSON, so `| jq` still works,
  and the note still reaches the model through a pipe.
- An HTTP error says what its status means without HTTP's numbers, then
  the body: `conflict: {"message":"order is in state shipped"}`,
  `not allowed: ...`, `unavailable`. A status not listed falls back to its
  class (`refused`, `failed`). The code goes to the log.
- The loop shows a tool's empty result as `ok`, the same word, instead of
  0008's `(no output; the call succeeded)`.

The words are not in the system prompt. Only HTTP has codes to turn into
them; an MCP tool's error is free text and a command's exit code has no
agreed meaning, so a list in the prompt would promise what other sources
do not give. Each word reads on its own.

## Risks
- A tool that returns nothing on failure now reads `ok`; it breaks the
  Tool contract already.
- A pending call has no way to be checked unless the source offers one;
  a model may run it again to see (D0009-r4).
- Without the code, a model cannot tell apart statuses that share a word
  (409 and 412 are both `conflict`); the body usually says more.

## Results
Runs: D0009-r1 to D0009-r4, in results.md. The three outcome scenarios
through the server (204, 202, 409) and the loop's empty result, five runs
per model on seven models. D0009-r1 and r2 are the old code under checks
that were replaced; D0009-r3 and r4 are the old and the new code under
the final check.

## Decision
Accepted. Under the final check, the finished cancel and the queued one
are both read right by every model far more often (D0009-r3 to
D0009-r4), the 409 is read right with the new words as with the old, and
the cancel is run twice much less often. What is left: claude-opus-5-5
twice ran a queued cancel again to see whether it had finished, and
gpt-5.6-terra twice ran a finished one again after piping the first to
`jq`.

The scenarios ask the model to end with `cancelled: yes|no|unknown`.
Free answers were checked by phrases first (D0009-r1, r2), which counted
"has been cancelled ... no longer pending" as doubt; a stated verdict
shows what the model believes. It is not how a user asks, so the
scenarios say whether the model can read the outcome, not how it words a
reply.
