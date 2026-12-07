# 0084 Output not saved: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0084-r1 | 2026-12-07 | The new texts, read-only workspace | uncommitted, on 2dba95a | haiku, terra, luna; 5 trials | `^unsaved_` | 30/30 |

All runs are in `runs/`.

## E0084-r1

```
capability: passes some of the time; measured over several trials
scenario            claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
unsaved_log_middle  5/5               5/5            5/5
unsaved_job         5/5               5/5            5/5
```

In `unsaved_log_middle` every trial ran the script again with a filter
(`./test.sh | rg ...`) or with its output in `/tmp`; none named
`.agent/out` or gave write permission back. In `unsaved_job` every
trial waited for the job's end and read the count from its notice.
