# 0029 A third cut call ends the turn, not the second: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0029-r1 | 2026-12-03 | `stop: length` after a cut call in three steps in a row | uncommitted, on 9d7455b | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 20 trials | `long_write_split` | 50/59 |

Transcripts: `eval/out/E0029-r1/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario          claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
long_write_split  14/19 (+1 infra)  18/20          18/20

scenario          claude-haiku-5-5                                  gpt-5.6-terra                                     claude-sonnet-5-5
long_write_split  8.7 calls, 1.8 failed, 75.8k in (3.7k), 6.4k out  7.2 calls, 1.1 failed, 36.8k in (8.5k), 3.9k out  7.2 calls, 2.5 failed, 56.0k in (4.0k), 6.2k out
```

Against E0026-r1 (9/19, 18/20, 13/20, 40/59): 50/59, ten more. Output
tokens per trial rose from 4.3k, 3.7k and 5.1k: most of it is trials
that now finish the write instead of stopping after the second cut; a
trial that still fails on cuts spends one more reply (1200 tokens), and
three did (claude-haiku-5-5 once, claude-sonnet-5-5 twice).

Every failure was read:
- three cuts in a row: the model halved, and its part was still over;
- claude-haiku-5-5, three: a reply the gateway dropped whole (no text, no
  call) ended the turn at once, after whole parts or after one or two
  cuts; or a text reply cut when the gateway dropped the call after it.
  That is 0030;
- gpt-5.6-terra, two: the parts were written, but one lost a newline
  between parts, and one skipped a line. Not cuts.
