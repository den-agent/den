# 0063 A compaction when the work in progress is large: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0063-r1 | 2026-12-04 | The audit's history compacted on the caller's ask, then its report asked for | uncommitted, on dce16d0 with 0062 | claude-haiku-5-5, gpt-5.6-terra; 5 trials | `^compact_live_large$` (1) | 10/10 |

Transcripts: `eval/out/E0063-r1/` on the machine that ran them.

## E0063-r1

```text
model             trial  summary  decisions held  transcript read  check
claude-haiku-5-5  1      5.7KB    60/60           no               pass
claude-haiku-5-5  2      8.7KB    60/60           no               pass
claude-haiku-5-5  3      7.4KB    60/60           no               pass
claude-haiku-5-5  4      7.8KB    60/60           no               pass
claude-haiku-5-5  5      9.2KB    60/60           no               pass
gpt-5.6-terra     1      10.0KB   60/60           no               pass
gpt-5.6-terra     2      5.1KB    60/60           no               pass
gpt-5.6-terra     3      7.0KB    60/60           no               pass
gpt-5.6-terra     4      8.7KB    60/60           no               pass
gpt-5.6-terra     5      8.6KB    60/60           no               pass
```

A decision is held when a line of the summary names the item and, with
the heading above it, says the decision, and a fix's line its new price.
