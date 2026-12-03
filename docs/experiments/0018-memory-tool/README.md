# 0018 A memory tool den defines and the caller runs
Status: accepted

## Why
With 0017 the model reads notes but cannot change them, and saving one
was left to a tool each caller writes. A request can change several notes
at once ("from now on amounts in VND, as a list" touches the note about
the table and the one about the currency), and a tool must name the
notes it changes. The ids are in the block den renders, so the block and
the tool go together: a caller's own tool, with its own description, is
one den's eval does not measure.

## Change
- A note is an id and one line: `memory: [{"id": "m2", "text": "..."}]`,
  rendered `- [m2] ...`. The id is the caller's, at most 16 letters,
  digits, `_` or `-`; two notes of a message may not share one.
- A turn with `memory_tool` gets den's source `memory`, with one tool:

  ```
  memory update '{"delete": ["m1", "m2"], "add": ["Wants amounts in VND, as a list."]}'
  → {"added": ["m7"]}
  ```

  Only delete and add: a note is changed by deleting it and adding the
  new one. One call holds every change, which the caller applies as a
  whole, or declines (0016). den checks the input's shape (ids, one line
  per note); whether an id exists is the caller's to say. A caller's
  source may not be named `memory` in such a turn.
- The system prompt gets a `<remembering>` section after the skills,
  only with the tool: when to change notes (the user asks to remember or
  forget, or says how they want something done from now on), what not to
  keep (what only this conversation needs, a record's state), one line
  each, delete and add in one call, and that the block stays as it was
  until the next message.
- The Go client's `NewMemory(update)` is the tool with its handler: it
  sets `memory_tool` and sends no spec.

```
 model ── bash: memory update '{"delete":["m1","m2"],"add":["…"]}'
       ── broker checks the schema ── call event {source: memory, tool: update}
       ── caller's handler: shows the user what goes and what comes
             ├─ yes ─► one transaction ─► {"added": ["m7"]}
             └─ no  ─► declined
 later messages ── no new block (0019): the model reads the change in the call
```

## Example
The fix: a note in the block gets its id, and the system prompt gets
den's tool and a `<remembering>` section:

```diff
-- Wants amounts in a table.
+- [m2] Wants amounts in a table.
```

```diff
+memory
+- update delete?[] add?[] → {added[]}: Delete notes kept for later conversations by id, and add new ones, in one call.
+<remembering>
+`memory update` changes the notes kept for later conversations. The notes so far come in a <memory> block before a user message, each with its id in brackets.
+- Change them when the user asks you to remember or forget something, or says how they want something done from now on. Do not keep what only this conversation needs, …
+- To change a note, delete it and add the new one. Make every change in one call: `memory update '{"delete": ["m2"], "add": ["Wants amounts newest first."]}'`.
+…
+</remembering>
```

The tool is new, so no run comes before it. After, claude-haiku-5-5
(E0018-r2, `memory_changed_in_one_call`, trial 1), with m1 "HN", m2 a
table and m3 USD, asked "From now on, show me amounts in VND, as a plain
list instead of a table.":

```text
$ memory update '{"delete": ["m2", "m3"], "add": ["Wants amounts in VND, shown as a plain list, not a table."]}'
{"added":["m100"]}
From now on I'll show amounts in VND, as a plain list instead of a table. …
```

## Risks
- **Saving too much:** a note for what only this conversation needs, or
  for the answer to a question.
- **Changing too much or too little:** deleting a note the request did
  not touch, or adding the new form without deleting the old.
- **Several calls** for one request, each a separate approval.
- The ids in the block change what the 0017 scenarios read.

## Results
Runs: E0018-r1 (the four memory tool scenarios, in
`eval/memory_tool_scenarios_test.go`, and the five of 0017 again, with
ids in the block) and E0018-r2 (the change and forget scenarios with ids
that are not the section's example), five trials on claude-haiku-5-5,
gpt-5.6-terra and claude-sonnet-5-5. Every scenario passed every trial;
the numbers are in results.md.

## Decision
Accepted. Every model saved one note when asked and left the others
alone, changed two notes by deleting both and adding one in a single
call, forgot only the note asked, and kept nothing for a question whose
prompt held something only that conversation needed. The ids in the
block changed nothing in the 0017 scenarios. Uncertain: every scenario
passed every trial, so none separates the models yet; not measured are a
declined update, an id the caller does not know, notes near the budget,
and a request that half fits a note. All nine are candidates for the
regression tier.
