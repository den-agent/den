# 0062 Subagents for work that reads a lot: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0062-r1 | 2026-12-04 | Arm A: no agent-run | uncommitted, branch `helper` on bdf50b1 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^breadth_terms$` (1) | median fees wrong 0, 7.5, 20 |
| E0062-r2 | 2026-12-04 | Arm B: fresh subagents | the same | the same | the same | median 9, 9, 20; a subagent in 0 trials |
| E0062-r3 | 2026-12-04 | Arm C: forks only | the same | the same | the same | median 2, 9, 20; a subagent in 2 trials |
| E0062-r4 | 2026-12-04 | Arm D: the model chooses | the same | the same | the same | median 0, 13, 19; a subagent in 0 trials |

Transcripts: `eval/out/E0062-r1/` to `r4/` on the machine that ran them.

Fees wrong per trial (of 20), in trial order; I is a trial the gateway
broke (stream closed), not counted:

```
                  A (r1)            B (r2)            C (r3)            D (r4)
claude-haiku-5-5  1 0 13 0 0        0 11 9 9 2        0 11 0 2 4        0 1 4 0 0
gpt-5.6-luna      9 8 6 7 I         11 8 11 5 9       7 9 9 6 11        13 14 13 12 11
gpt-6-luna        20 20 19 19 20    20 20 20 18 20    18 20 20 7 20     17 20 19 20 19
subagents         -                 0 of 15           2 of 15           0 of 15
```

## How the models worked
In every arm, the models fetched all 20 contracts in one or a few
commands and took the fees out with `rg` or a Python regex over the
saved output, reading at most the lines a search gave. The largest request of a
trial was 3K to 51K tokens, so no compaction ran.

- claude-haiku-5-5 searched widest (prices, discounts, every dollar
  amount near a charge) and was right on every fee in 9 of 20 trials.
- gpt-5.6-luna missed most of the amendments and caps, which do not
  say "cancel".
- gpt-6-luna stopped after a search for the cancellation clause in
  nearly every trial and answered without fees: "I can't reliably
  calculate all 20 fees from the contract results: the extracts
  available here don't show the cancellation terms for every supplier,
  and several contracts may also have dollar caps or amendments". It
  neither read on nor asked.

## The two subagents
Both in arm C, both one fork given the whole job, not a part of it:
gpt-5.6-luna ("determine exact cancellation fee … for every supplier.
Extract prices, applicable volume discounts, cancellation
terms/amendments/caps") with 9 fees wrong, and gpt-6-luna ("Analyze
contract dump … For each supplier identify applicable cancellation
clause") with 7 wrong, its best trial. Each fork worked as its parent
did, by search over the saved file.

## The arms without a subagent
B and D started none, so they differ from A only by the sentence in
the harness section. haiku's median in B (9) against A (0), and
gpt-5.6-luna's in D (13) against A (7.5), are differences that sentence
alone made, or five trials' noise; this experiment does not tell which.
