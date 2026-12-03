# 0025 A tool's note names the tool
Status: accepted

## Why
A caller's tool that returns nothing prints `ok` on stderr, and one
accepted but not finished prints `accepted, not finished yet` (0009).
Through a pipe, which `<tools>` asks for (`filter it with jq in the same
call`), the note could come from any command in the pipe: `jq` prints
nothing for an empty stdin, and the model is left with a bare `ok`. In
E0024-r1 and E0024-r2, every trial of gpt-5.6-terra that failed
`outcome_done` (seven of ten) had piped the cancel to `jq`, then called
it again without the pipe to see what it returned, or answered that it
could not confirm the cancel.

## Change
The two notes say whose they are, as the empty-stdin error already does
(`shop cancelOrder got no input on stdin, …`):

```
shop cancelOrder: ok, no result
shop cancelOrder: accepted, not finished yet
```

The words of the outcome stay as 0009 measured them; only the name of
the tool, and "no result" after `ok`, are added. Nothing is added to the
system prompt.

## Example
The fix, in the note agent-tool writes on stderr:

```diff
- ok
+ shop cancelOrder: ok, no result
- accepted, not finished yet
+ shop cancelOrder: accepted, not finished yet
```

Before, gpt-5.6-terra (E0025-r1, `outcome_done`, trial 2) piped the
cancel to `jq`, read a bare `ok`, and cancelled again to see what it
returned:

```text
$ shop cancelOrder '{"id":"SN-2001"}' | jq '{id, status, message}'
ok
$ shop cancelOrder '{"id":"SN-2001"}' | jq .
ok
Order SN-2001 has been cancelled.
```

After (E0025-r2, trial 2), one call:

```text
$ shop cancelOrder '{"id":"SN-2001"}' | jq '{id, status, message}'
shop cancelOrder: ok, no result
Order SN-2001 has been cancelled.
```

## Scenarios
`outcome_done`, `outcome_queued`, `outcome_refused`, ten trials, and the
whole suite once (five trials), with the checks unchanged.

Decided before the runs: accepted if `outcome_done` does not fall on any
model and `outcome_queued` keeps reading the pending note as not done.

## Risks
- `ok, no result` read as a failure ("returned nothing, so I can't
  confirm").
- A longer note on every empty result.

## Results
Runs: E0025-r1 (before) and E0025-r2 (after), the three outcome
scenarios with ten trials, and E0025-r3, the whole suite after with five
(results.md). gpt-5.6-terra read an empty cancel through `| jq` as done
in every trial after, and `outcome_queued` rose too; the other models
passed every trial in both arms; the whole suite moved
within noise.

## Decision
Accepted. A note says whose it is, as an error already did, and a model
that pipes the call reads it as the tool's. Uncertain: one model was
moved, on one kind of tool.
