# 0063 A skill that requires a subagent: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0063-r1 | 2026-12-04 | the reading step done alone or by a subagent per contract | uncommitted, branch `helper` on a11dfe6 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^delegate_read_` (2) | median fees wrong, self 0, 4, 20; subagent 0, 1, 9 |
| E0063-r2 | 2026-12-04 | five more trials of the same | uncommitted, branch `helper` on a11dfe6 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^delegate_read_` (2) | over ten trials, self 0, 5.5, 20; subagent 0, 1.5, 9 |

## E0063-r1

```
scenario                claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
delegate_read_self      3/5               0/5           0/5
delegate_read_subagent  4/5               2/5           0/5
```

Fees wrong per trial (of 20), subagents started, and medians of
uncached input tokens and seconds:

| Arm | Model | Fees wrong | Subagents | Uncached | Seconds |
|---|---|---|---|---|---|
| self | claude-haiku-5-5 | 0, 0, 18, 0, 1 | 0 | 46K | 256 |
| self | gpt-5.6-luna | 7, 3, 3, 4, 4 | 0 | 60K | 358 |
| self | gpt-6-luna | 20, 20, 20, 20, 20 | 0 | 7K | 38 |
| subagent | claude-haiku-5-5 | 1, 0, 0, 0, 0 | 20 in each | 155K | 93 |
| subagent | gpt-5.6-luna | 1, 0, 3, 0, 5 | 20 in each | 234K | 228 |
| subagent | gpt-6-luna | 9, 20, 7, 9, 20 | 40, 32, 40, 20, 21 | 356K | 438 |

- gpt-6-luna alone read a contract or two, searched the rest, and gave
  up with no fee, in every trial, though the skill says every contract
  must be read in full.
- gpt-6-luna's subagents, in 3 trials, took the `[...]` den shows
  between the head and tail of a long output for text missing from the
  contract ("the pricing and cancellation clauses are replaced with
  `[...]`") and reported no fee; two trials lost all 20 fees to it.
  Started again for the same contract, a subagent did the same.

## E0063-r2

```
scenario                claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
delegate_read_self      5/5               0/5           0/5
delegate_read_subagent  3/5               1/5           0/5
```

| Arm | Model | Fees wrong | Subagents |
|---|---|---|---|
| self | claude-haiku-5-5 | 0, 0, 0, 0, 0 | 0 |
| self | gpt-5.6-luna | 10, 4, 10, 7, 12 | 0 |
| self | gpt-6-luna | 20, 20, 20, 18, 20 | 0 |
| subagent | claude-haiku-5-5 | 0, 1, 0, 20, 0 | 20, 20, 20, 20, 22 |
| subagent | gpt-5.6-luna | 3, 1, 2, 4, 0 | 20 in each |
| subagent | gpt-6-luna | 13, 5, 3, 5, 14 | 24, 20, 20, 31, 20 |

- claude-haiku-5-5's trial with 20 wrong: it started the subagents with
  the shell's `&` into files, not as jobs, looked once, answered that no
  fee had come yet, and the turn's end stopped them all, after 13
  seconds.
- The `[...]` misreading again, in gpt-6-luna's subagents (3 trials)
  and now in gpt-5.6-luna's (3 trials).

## Over ten trials

| Model | self, median | subagent, median | Subagent started |
|---|---|---|---|
| claude-haiku-5-5 | 0 | 0 | 10 of 10 |
| gpt-5.6-luna | 5.5 | 1.5 | 10 of 10 |
| gpt-6-luna | 20 | 9 | 10 of 10 |
