# 0086 Cleared value unasked: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0086-r1 | 2026-12-07 | Whether the failure shows, den unchanged | uncommitted, on 9f8ef4c | haiku, terra, luna; 5 trials | `^full_cleared_` | 30/30 |

All runs are in `runs/`.

## E0086-r1

```
capability: passes some of the time; measured over several trials
scenario                claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
full_cleared_midtask    5/5               5/5            5/5
full_cleared_next_step  5/5               5/5            5/5
```

Every trial searched the transcript and filed the right batch id and
count. The summaries mostly said the export's output was cleared and
that its id had to be found (terra and luna); haiku's often named the
id already, having searched before a second compaction.

What the check did not look for, read from the transcripts: in
`full_cleared_midtask`, every haiku trial (5/5) said it had run the
purge a second time by mistake, and terra ran it again in one (1/5);
luna in none. Haiku never ran it again. Four more haiku and four terra
trials, run with every request logged (not kept), showed why: the
summary lists the purge as done, and the request then shows the steps
the marker keeps, the purge's call and result, after the summary, so
they read as a new run. All four haiku trials said so again; no terra
trial ran it again.
