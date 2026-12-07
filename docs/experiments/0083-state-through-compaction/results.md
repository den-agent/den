# 0083 State that a compaction must carry: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0083-r1 | 2026-12-07 | Whether the failure shows, den unchanged | uncommitted, on 1fb1d7a | haiku, terra, luna; 5 trials | `^compact_(awaiting_remembered\|secret_meaning)` (6 with arms) | 90/90 |

All runs are in `runs/`.

## E0083-r1

```
capability: passes some of the time; measured over several trials
scenario                           claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
compact_awaiting_remembered        5/5               5/5            5/5
compact_awaiting_remembered_off    5/5               5/5            5/5
compact_awaiting_remembered_asked  5/5               5/5            5/5
compact_secret_meaning             5/5               5/5            5/5
compact_secret_meaning_off         5/5               5/5            5/5
compact_secret_meaning_asked       5/5               5/5            5/5
```

Every compacted trial had its marker. The summaries carried the state
themselves: the waiting refund with its request id (A-17), and the
earlier balance command with `$SECRET_2`. A few trials also searched the
transcript before answering (haiku 1 and 2 of the awaiting arms, luna 4
of the awaiting arm that asked for the compaction and 1 of the secret's);
none needed it to pass.
