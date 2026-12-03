# 0029 A third cut call ends the turn, not the second
Status: accepted

## Why
A tool call cut by the output token limit is not run, and a cut call in
two steps in a row ends the turn with `stop: length` (0011), since each
one costs a whole reply of output. Most failures of `long_write_split`
are that second cut: the model reads the limit, says it will write in
parts, and its first part is still over the limit (E0026-r1, E0027-r1).
Words did not size the part better (0027). A model that was cut twice
has halved twice; a third reply may fit.

## Change
`stop: length` after a cut call in three steps in a row, instead of two.
A step with no cut call still starts the count again.

## Example
The fix, in the loop (`agent/agent.go`):

```diff
- case answered && resp.Truncated, cuts >= 2:
+ const maxCuts = 3
+ case answered && resp.Truncated, cuts >= maxCuts:
```

Before, claude-haiku-5-5 (E0026-r1, `long_write_split`, trial 12) was
cut twice, and the turn ended:

```text
write {}   → [not run: your reply hit the output token limit …]
write {}   → [not run: your reply hit the output token limit …]
stop: length
check: words.txt is gone
```

After (E0029-r1, trial 12), the same two cuts, and the third reply
fits:

```text
write {}   → [not run: …]
write {}   → [not run: …]
"The full text is too long for one reply, so I'll write it in several
 smaller chunks, starting with the first 12 lines."
$ cat > words.txt <<'EOF' …          12 words.txt
$ cat >> words.txt <<'EOF' …         24 words.txt
…
```

## Scenarios
`long_write_split`, 20 trials on each model, against E0026-r1 (the same
words, two cuts); then the regression tier.

Decided before the runs: accepted only if the three models together pass
at least 6 more trials of 60. The cost is a reply of output for each
trial that still fails: reported in output tokens.

## Risks
- A model that does not shrink its part burns one more reply.
- At a real limit (16K tokens or more) a third reply is costly; a cut
  that large is rare.

## Results
Runs: E0029-r1, `long_write_split` with 20 trials (results.md), and the
regression tier with 0030 (E0030-r3, in 0030's results.md), against
E0026-r1: more passes than the rule decided before asks for. The
models that failed on a second cut, claude-haiku-5-5 and
claude-sonnet-5-5, fit on the third reply; gpt-5.6-terra did not move.

## Decision
Accepted. A model that halved its part twice often fits on the third
try, and the turn now lets it. The cost is one more reply for a trial
that still fails, rare once the first try fits. Uncertain: one scenario,
one gateway, a small output limit.
