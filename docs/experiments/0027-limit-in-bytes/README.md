# 0027 A cut call's limit also in bytes
Status: rejected

## Why
After 0026, most failures of `long_write_split` are a second cut call
right after the first: told the limit is 1200 tokens, the model splits
the write, and its first part is still over it, so the turn stops. A
model writes text, not tokens, and cannot count the one in the other.

## Change
The limit is also given as a size of text, three bytes a token, which
most text has or more:

    [not run: your reply hit the output token limit (1200 tokens for a
    whole reply, about 4KB of text) in the middle of this call, …]

## Example
The change, taken out again:

```diff
- [not run: your reply hit the output token limit (1200 tokens for a whole reply) in the middle …
+ [not run: your reply hit the output token limit (1200 tokens for a whole reply, about 4KB of text) in the middle …
```

After, claude-sonnet-5-5 (E0027-r1, `long_write_split`, trial 11) read
the size, said it would split, and its first part was still over:

```text
write {}   → [not run: … (1200 tokens for a whole reply, about 4KB of text) …]
"I'll write the file in several smaller pieces, because the whole text
 is too long for one call."
write {}   → [not run: … about 4KB of text) …]
check: words.txt is gone
```

## Scenarios
`long_write_split`, 20 trials on each model, against E0026-r1; then the
regression tier.

Decided before the runs: words are added, so accepted only if the three
models together pass at least 6 more trials of 60, and no model falls by
5 or more.

## Risks
- Parts sized to "4KB" are still over the limit for text with more
  tokens a byte (Vietnamese, code).

## Results
Run: E0027-r1, `long_write_split` with 20 trials (results.md), against
the limit in tokens alone (E0026-r1): no rise, claude-sonnet-5-5 lower,
the others within a trial. The
failures are the same as before: the model says it will write in parts,
and its first part is over the limit.

## Decision
Rejected, and taken out: the words were added, and nothing rose. The
size of a first part is not what the result tells the model; what to try
next is the loop's (how many cuts end a turn), not the words.
