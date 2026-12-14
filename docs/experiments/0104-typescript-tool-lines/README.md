# 0104 TypeScript tool lines
Status: accepted

## Why
A tool's line shows each input field's name and, for an object, `{}`
(R-CALL-14): what an object or a list's objects hold is not shown. A
caller's turn asked the person questions with a tool whose line was

    ask questions[]{}: Ask the person questions only they can answer, as a card in the chat.

The model wrote each question as `{"question": ..., "type": "text"}`, the
names it expected; the item's field is `prompt`. The call was refused,
the model ran `help` and called again. A field that may take one of
several objects (`anyOf`, `oneOf`) shows nothing at all, so the line of
an MCP server's `move-pages` read `new_parent page_or_database_ids[]`,
with no sign that `new_parent` is an object, nor of the `type` values
that tell its shapes apart. 0099 showed a result's nested fields; an
input's are what a call is refused for.

The line's notation is den's own, explained by a legend in `<tools>`.
TypeScript types say the same and more at every level (a field's type,
`?:` for optional, a union of literals, each shape of a union), and
models read them without a legend: one provider renders its function
tools as TypeScript types in its own prompt format.

## Change
A tool's line writes its input and its result as TypeScript types:

    ask {questions: {prompt: string, suggestedAnswers?: {answer: string, description?: string, recommended?: boolean}[], allowsFreeText?: boolean}[]} → {answered: boolean, answers?: {question: string, answer: string | null}[], note?: string}: Ask the person ...

- A field is `name?: type` when it is optional, at every level; an enum
  of at most eight values is a union of its literals; a number's range is
  a comment after it (`number /* 1..50 */`); a field that takes a file is
  `path`; an object with no fields of its own is `Record<string, T>`.
- The shapes a field may take stay a union, not merged as 0099's result
  shapes were: `{type?: "page_id", page_id: string} | {type: "workspace"}`.
- Nested objects show their fields to three levels of braces (`object`
  past them), while a type takes at most 1KB (0099's 600 bytes was for
  the old, shorter notation) and the tool list stays within its budget.
  Past the budget, results go first, down to no result, and then inputs
  lose levels. (Changed after E0104-r13, arm C below: results first lost
  levels only down to their top-level fields, arm B.)
- The legend in `<tools>` and in agent-tool's list says the lines are
  TypeScript types, and what `path` and the range comment are.

## Plan, written before the runs
- Scenario `input_fields_nested` (capability): a `shipments create` tool
  whose input is a list of parcels (`{contents, grams}`) and a `to` that
  is a store (`{kind: "store", storeId}`) or an address. The prompt asks
  for two parcels to store ST-01. The check: the shipment asked for was
  booked, and no call to `create` was refused for its input.
- Arms: A is today's line, B the TypeScript one; five trials each on
  claude-sonnet-5-5 and claude-haiku-5-5. Also read from the transcripts:
  the refused calls, and whether a trial ran `help` before its first call.
- Added after E0104-r1 and r2, where 19 of 20 trials in both arms ran
  `help` before booking, a write: scenario `input_fields_nested_ask`
  (capability), the caller's case. A `user ask` tool with the caller's
  schema (each question's text is `prompt`), a memory note that the
  person likes to be asked with it, and the caller's prompt, "giúp tôi
  tạo slide ppt đẹp tầm 20 trang". The check: the model asked, and no
  call to `ask` was refused for its input. Arms A and B, five trials each
  on claude-sonnet-5-5, claude-haiku-5-5 and claude-opus-5-5, the
  caller's model.
- Then the regression tier at B on the same two models, with reader
  claude-sonnet-5-5, against E0102-r13 (the line that is main's). Bar:
  no cell that fails after the change and passes again in five trials
  before it.
- Cost: the bytes of the regression tier's tool lines and of the large
  catalogue fixtures, before and after.
- Added after E0104-r7, where `catalog_unnamed_security` failed on
  claude-haiku-5-5: that cell, A and B, fifteen trials each. After B
  passed fewer, two arms that make a list past the budget shorter: C
  drops the results first, D also drops a plain scalar field's type at
  its shallowest. Then every catalogue scenario at C and at A, three
  trials on both models.
- Added after E0104-r3 to r6: the check of `input_fields_nested_ask`
  counts the calls that reached the `ask` tool, past the runtime's check
  of their input, not the bash command's exit code; the transcripts of
  r3 to r9 are scored again by the same rule.

Decision rule: accepted if B passes more trials of `input_fields_nested`
than A and holds the regression bar. If A passes as many, the decision
rests on the calls and tokens each arm spends (a `help` first is a call
B does not need) and on the regression bar.

## Results
The runs are in [results.md](results.md).

- `input_fields_nested` does not tell the arms apart: both passed 10/10,
  and 19 of 20 trials ran `help` before booking, a write (E0104-r1,
  E0104-r2).
- `input_fields_nested_ask`, the caller's case: A passed 39/45 over three
  pairs of runs and B 45/45 (E0104-r3 to E0104-r6, E0104-r8, E0104-r9,
  scored again by the fixed check). Every A trial that did not run
  `help` first wrote each question as `{"question": ...}` and was
  refused, six in all; no B trial ran `help` or was refused. On sonnet and haiku, B asked in one call and
  about 6.7K input tokens, where A took two and about 11K.
- The regression tier at B against E0102-r13: one cell up, none down,
  278 the same (E0104-r7). The one cell that failed and had passed
  before has no `<tools>` section, so B's change does not reach it.
- `catalog_unnamed_security` on haiku, whose turn carries five large
  catalogues past the budget: A 14/15 (E0104-r11, E0104-r12), B 7/15
  (E0104-r10, E0104-r13; p = 0.014). B's list at its shallowest was 72%
  longer for GitHub. C, which drops the results first past the budget,
  passed 15/20 (E0104-r14, E0104-r16); D, shorter than main's list, 6/10
  (E0104-r15), so the bytes alone are not the cause.
  Every miss in every arm is the same choice: the model searched GitHub
  for the project, found nothing and asked, without trying Supabase.
- Every catalogue scenario, three trials on both models: C 90/90, A
  88/90, A's two misses on that same cell (E0104-r17, E0104-r18). From
  E0104-r11 to E0104-r18 the cell passed 16/18 at A and 18/23 at C.
- C on the caller's case: 15/15, no `help`, nothing refused (E0104-r19).
- Cost: within the budget a line is longer than main's (the caller's own
  catalogue, a question tool and 44 tools of an MCP server, from 6.3KB to
  11.2KB). Past it, with no results, GitHub's lines take 27.4KB against
  main's 25.3KB, and Sentry's 34.1KB against 30.9KB.

## Decision
Accepted with arm C: a tool's line writes its input and its result as
TypeScript types, and past the budget the results go before the inputs
lose a level. The caller's case is the one this was for, and B and C
removed every refused call and every `help` first in it. B's results
past the budget cost a large catalogue a source; C holds every
catalogue scenario. A list within the budget reads the same in B and
C, so E0104-r7's regression tier stands for C, and E0104-r17 covers the
lists past the budget.
