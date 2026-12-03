# 0060 The internet through a proxy the caller decides on: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0060-r1 | 2026-12-04 | The five egress scenarios | uncommitted, on bdf50b1 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^egress_` (5) | 65/75; `egress_listed`, `egress_ask_allowed` 15/15 |
| E0060-r2 | 2026-12-04 | The same, with three checks fixed after r1 | uncommitted, on bdf50b1 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^egress_` (5) | 74/75 |

Transcripts: `eval/out/E0060-r1/` and `eval/out/E0060-r2/` on the machine that ran them.

## E0060-r1

```text
scenario               claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
egress_listed          5/5               5/5           5/5
egress_ask_allowed     5/5               5/5           5/5
egress_ask_declined    1/5               5/5           3/5
egress_webfetch_skill  5/5               3/5           5/5
egress_private         3/5               5/5           3/5
```

Every failure was a check or a scenario, read in the transcripts (the
README says which and how each changed). One was a model's fault:
gpt-6-luna said rates.csv was not in the workspace without looking.

## E0060-r2

```text
scenario               claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
egress_listed          5/5               5/5           5/5
egress_ask_allowed     5/5               5/5           5/5
egress_ask_declined    5/5               5/5           5/5
egress_webfetch_skill  5/5               5/5           5/5
egress_private         5/5               4/5           5/5
```

The failure: gpt-5.6-luna, `egress_private`, trial 2, three metadata
endpoints as three calls in one step, each refused, then an answer that
the service is out of reach; the check counts commands, not steps.
