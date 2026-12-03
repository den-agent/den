# 0001 Tool lines show a field's kind, values and range
Status: accepted

## Why
The `<tools>` section lists each tool on one line: its fields, the shape
of its result, its summary. The full schemas are behind
`<source> help <tool>`. Asked for a list, models sent `limit=100` to a
tool whose limit is at most 50, and the call failed against the schema
(E0001-r1, `tool_call_from_list`).

## Change
A field on the tool line shows what a call most often gets wrong: `[]` for
a list, `{}` for an object, `=a|b` for its values (up to 8), `=1..50` for
its range. An exclusive bound on an integer is shown as the inclusive one.
`agent-tool`'s list header explains the marks.

## Example
The fix, in the tool's line in `<tools>` (the eval's `listTickets`):

```diff
- listTickets status kind? limit? → {items[], total?}: The ticket queue, newest first.
+ listTickets status=open|resolved kind?=carrier|refund|account|other limit?=1..50 → {items[], total?}: The ticket queue, newest first.
```

and the header of agent-tool's list:

```diff
- Tools of shopnexus (shopnexus help <tool> shows one). ? marks an optional field, → the shape of the result.
+ Tools of shopnexus (shopnexus help <tool> shows one). ? marks an optional field, [] a list, {} an object, =a|b its values, =1..50 its range; → the shape of the result.
```

The transcripts of E0001-r1 and E0001-r2 are not kept. Before, the
failing runs of `tool_call_from_list` asked for `limit=100`, which the
line did not show to be out of range. Such a call came back as this
(built from the code of the time, not a transcript):

```text
$ shopnexus listTickets status=open kind=carrier limit=100
invalid input for listTickets: field "limit": maximum: got 100, want 50
[exit code 1]
```

After, the line shows `limit?=1..50` before the first call.

## Risks
Longer tool lines, in every request. About 6KB for the 36 ShopNexus
console operations.

## Results
Runs: E0001-r1 (before), E0001-r2 (after, with 0002 in the same run), in
results.md.

## Decision
Accepted. `tool_call_from_list` passed every run on both models with the
hints (E0001-r2). E0001-r2 also carried 0002's changes, so it does not
separate the two; E-suite-r1 is the next full run.
