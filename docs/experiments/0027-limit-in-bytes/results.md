# 0027 A cut call's limit also in bytes: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0027-r1 | 2026-12-03 | The cut call's limit as "1200 tokens for a whole reply, about 4KB of text" | uncommitted, on 9d7455b | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 20 trials | `long_write_split` | 37/60 |

Transcripts: `eval/out/E0027-r1/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario          claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
long_write_split  10/20             18/20          9/20
```

Against E0026-r1 (9/19, 18/20, 13/20): claude-haiku-5-5 10/20,
gpt-5.6-terra 18/20, claude-sonnet-5-5 9/20. claude-sonnet-5-5's eleven
failures are all a second cut right after the first, as before: "The
text is too long for one call, so I'll write it in several parts", and
a first part still over the limit.
