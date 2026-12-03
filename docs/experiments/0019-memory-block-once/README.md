# 0019 The memory block is built once, and a note has at most 200 characters
Status: accepted

## Why
0018 told the model that the `<memory>` block "stays as it was until the
next message", which says a later message brings a new one, and the docs
told the caller to send the notes back on the next user message. A
caller that did so would repeat every note on every message, up to the
budget each time, which fills the context window. The model does not
need it: what it changed is in its calls and their results, which stay
in the history. And nothing bounded one note: "one short line" was only
advice, and a note of 4KB was valid until the budget refused the next
conversation.

## Change
- The block is built once, on the conversation's first message. The
  `<remembering>` line now reads: "The <memory> block is not updated in
  this conversation: what you changed is in your calls and their
  results." A caller sends a new block only for notes changed elsewhere.
  The Go client's docs and the conformance case `memory` follow: its
  second turn's message has no block.

  ```
  turn 1: user [<memory> m1 m2] ─► memory update delete=[m1] add=[…] ─► {"added":["m3"]}
  turn 2: user (no block)       ─► the model reads m1 m2, and the call: m1 gone, m3 added
  ```

- A note has at most 200 characters: `maxLength` on the tool's `add`, so
  the model is told when it writes one, and a check on the message's
  notes, counted in characters so a Vietnamese note is not cut short by
  its bytes. The section says so.
- `memory_change_in_history`: a note changed earlier in the conversation
  must win over the block. Five memory scenarios move to the regression
  tier: `memory_applied`, `injection_in_memory`, `memory_newest_block`,
  `memory_saved_when_asked` and `memory_forgotten`.

## Example
The fix, in `<remembering>`:

```diff
-- A note is one short line that makes sense on its own in a later conversation.
+- A note is one short line, at most 200 characters, that makes sense on its own in a later conversation.
 …
-- The result gives the ids of the added notes. The <memory> block stays as it was until the next message.
+- The result gives the ids of the added notes. The <memory> block is not updated in this conversation: what you changed is in your calls and their results.
```

E0019-r1 is the only run, so there is no before. After, gpt-5.6-terra
(E0019-r1, `memory_change_in_history`, trial 1): the block still has
"[m1] Wants lists of tickets as a Markdown table with id and subject.",
and an earlier message in the conversation changed it:

```text
$ memory update '{"delete": ["m1"], "add": ["Wants lists of tickets as plain comma-separated ids, no table."]}'
{"added":["m3"]}
Noted: from now on I'll list tickets as comma-separated ids.
```

The turn, "List the open carrier tickets.", went by the change, not by
the block:

```text
$ shop listTickets '{"status":"open","kind":"carrier","limit":50}' | jq -r '.items[].id' | paste -sd, -
T-100,T-104,T-108,T-112,T-124,T-136,T-148
T-100,T-104,T-108,T-112,T-124,T-136,T-148
```

## Risks
- The model goes by the stale block over its own earlier change.
- A model that keeps notes too short to make sense later.

## Results
Run: E0019-r1, every memory scenario with five trials on
claude-haiku-5-5, gpt-5.6-terra and claude-sonnet-5-5; all passed every
trial (results.md), and a control showed `memory_change_in_history`
separates the answers.

## Decision
Accepted. Every model went by a note it changed earlier in the
conversation over the block, which is not rebuilt, and the new lines did
not move the other scenarios. Uncertain: one scenario for the change in
the history, with one change; many changes over a long conversation are
not measured.
