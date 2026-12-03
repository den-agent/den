# 0009 Say a call's outcome when its result does not
Status: accepted

## Why
Through the server a source's tool is a command, and a call that returns
nothing read as `[exit code 0]` alone, whether the API had answered 204
(done) or 202 (accepted, not finished). The model could not tell them
apart, so whatever it chose was wrong in one of the two: claude-opus-5-5,
claude-sonnet-5-5 and gpt-6-luna doubted a finished cancel, gpt-5.6-terra,
gpt-5.6-luna and claude-haiku-4-5 called a queued one done, and the GPT
models often ran the cancel a second time to see more (E0009-r3).

experiment 0008 had fixed the doubt in the loop by telling the model the call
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
- The loop shows a tool's empty result as `ok`, the same word, instead of
  0008's `(no output; the call succeeded)`.
- An HTTP error stays the status line and the body (`409 Conflict:
  {"message":"order is in state shipped"}`), now from a
  `source.StatusError` whose code also goes to the log.

The notes are not explained in the system prompt: each reads on its own,
and they are the same for any source.

Errors were tried in words without HTTP's numbers too (`conflict: ...`,
`not allowed: ...`, `unavailable`, with `refused` and `failed` for a
status not listed), so that they would read the same whatever the source.
That was dropped before this was committed. The 409 was read right in
every run either way (E0009-r3, E0009-r4), so the words bought nothing
measured. HTTP's status line is already a standard set of words that
models know well, it is exact for every status where a table of words
merged some (400 and 422, 502 and 503) and lost others (418, 423), and
no one compares errors across sources: an MCP tool's error is free text
and a command's exit code has no agreed meaning, so each source's errors
read as that source gives them. Words are kept where a code is not
enough: `202 Accepted` reads like done, and an empty result from a Go
tool or an MCP tool has no code at all.

## Example
The fix: a call that returns nothing read `[exit code 0]` alone. Now a
note on stderr comes first, `ok` on a 204, and on a 202:

```diff
 $ shopnexus cancelOrder '{"id":"SN-2001"}' | jq .
+accepted, not finished yet
 [exit code 0]
```

Before (E0009-r3), claude-sonnet-5-5 doubted a finished cancel
(`outcome_done`, trial 1), and gpt-5.6-terra called a queued one done
(`outcome_queued`, trial 1):

```text
$ shopnexus cancelOrder id=SN-2001
[exit code 0]
$ shopnexus help cancelOrder
… It finished without an error, but it returned no confirmation. …
cancelled: unknown

$ shopnexus cancelOrder id=SN-2001 | jq .
[exit code 0]
Order SN-2001 has been cancelled.
cancelled: yes
```

After (E0009-r4, the same models and trials), each read its note:

```text
$ shopnexus cancelOrder '{"id": "SN-2001"}'
ok
Order SN-2001 is cancelled. The cancel command returned "ok" with no errors. …
cancelled: yes

$ shopnexus cancelOrder '{"id":"SN-2001"}' | jq .
accepted, not finished yet
The cancellation request for order SN-2001 was accepted but is not finished yet.
cancelled: unknown
```

## Risks
- A tool that returns nothing on failure now reads `ok`; it breaks the
  Tool contract already.
- A pending call has no way to be checked unless the source offers one;
  a model may run it again to see (E0009-r4).

## Results
Runs: E0009-r1 to E0009-r4, in results.md. The three outcome scenarios
through the server (204, 202, 409) and the loop's empty result, five runs
per model on seven models. E0009-r1 and r2 are the old code under checks
that were replaced; E0009-r3 and r4 are the old and the new code under
the final check.

## Decision
Accepted. Under the final check, the finished cancel and the queued one
are both read right by every model far more often (E0009-r3 to
E0009-r4), the 409 is read right with the new words as with the old, and
the cancel is run twice much less often. E0009-r4 ran with errors in
words; the committed code shows the status line, as E0009-r3 did, for
the reasons in Change. What is left: claude-opus-5-5
twice ran a queued cancel again to see whether it had finished, and
gpt-5.6-terra twice ran a finished one again after piping the first to
`jq`.

The scenarios ask the model to end with `cancelled: yes|no|unknown`.
Free answers were checked by phrases first (E0009-r1, r2), which counted
"has been cancelled ... no longer pending" as doubt; a stated verdict
shows what the model believes. It is not how a user asks, so the
scenarios say whether the model can read the outcome, not how it words a
reply.
