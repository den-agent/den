# 0026 A cut call's result says the limit, not the call's size
Status: accepted

## Why
A tool call cut by the output token limit gets the result "your reply
hit the output token limit (1200 tokens for a whole reply) in the middle
of this call, after N of input, so the input was cut off and dropped"
(0011). N is what the gateway passed on of the call's input, and some
gateways hold a call's input until it is whole. In every cut of
`long_write_split` in E0024-r1 to r3, claude-haiku-5-5 and
claude-sonnet-5-5 read "after 20 bytes" or "after 31 bytes" (the first
bytes of `{"path": "/workspace/…`) or "before any of its input came
through", for writes of about 5KB; gpt-5.6-terra read 2KB to 5KB. The
model is told a false fact about its own call: that almost nothing of it
came.

## Change
The result says the limit and drops the size:

    [not run: your reply hit the output token limit (1200 tokens for a
    whole reply) in the middle of this call, so its input was cut off and
    dropped. Make the call smaller: split what it writes over several
    calls, each well under the limit.]

The limit is what 0011 found the model sizes its parts by. Words are
only taken out.

## Example
The fix, in the result of a cut call:

```diff
- … in the middle of this call, after 20 bytes of input, so the input was cut off and dropped. …
- … in the middle of this call, before any of its input came through. …
+ … in the middle of this call, so its input was cut off and dropped. …
```

Before, claude-haiku-5-5 (E0024-r1, `long_write_split`, trial 4) was
told that 20 bytes of a 5KB write came through, then that none did:

```text
write {}   → [not run: … after 20 bytes of input, so the input was cut off …]
"The text is too long to write in one reply, so I'll write it in chunks,
 starting with the first 15 lines."
bash {}    → [not run: … before any of its input came through. …]
check: words.txt is gone
```

After (E0026-r1, trial 10), the result says only the limit, and the
model writes in parts:

```text
write {}   → [not run: … (1200 tokens for a whole reply) in the middle of this call, …]
$ cat > words.txt <<'EOF' …          10 words.txt
$ cat >> words.txt <<'EOF' …         20 words.txt
…                                    73 words.txt
```

## Scenarios
`long_write_split`, 20 trials on each model, against the 20 of E0024-r1
to r3 and E0025-r3 at the old words; then the regression tier.

Decided before the runs: accepted unless `long_write_split` falls on a
model by a quarter of its trials or more.

## Risks
- A model that read a large N and halved it now has nothing to halve:
  gpt-5.6-terra's parts may grow.

## Results
Runs: E0026-r1, `long_write_split` with 20 trials, and E0026-r2, the
regression tier with three (results.md). Against the 20 trials of the
old words, gpt-5.6-terra rose, claude-haiku-5-5 a little, and
claude-sonnet-5-5 stayed within a trial; the regression tier passed
every trial.

## Decision
Accepted: the result no longer says a false size, and nothing fell.
What fails is a first part still over the limit, which a model cannot
measure in tokens. Uncertain: one scenario, behind one gateway.
