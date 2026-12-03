# 0060 A focus for a compaction the caller asks for: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0060-r1 | 2026-12-04 | The two focus scenarios and the baseline with no focus | uncommitted, on bd8f9bc | claude-haiku-5-5, gpt-5.6-terra; 5 trials | `^compact_focus_` (3) | 17/30; the summary held the focused detail 10/10 with a focus, 0/10 without |

Transcripts: `eval/out/E0060-r1/` on the machine that ran them.

## E0060-r1

```text
scenario                    claude-haiku-5-5  gpt-5.6-terra
compact_focus_kept          2/5               5/5
compact_focus_kept_nofocus  0/5               0/5
compact_focus_rule_kept     5/5               5/5
```

Counted in the transcripts, not by the eval: whether the marker's
summary holds bin 327's units, and whether the answer gives them.

```text
arm                         model             summary holds it  answer gives it
compact_focus_kept          claude-haiku-5-5  5/5               5/5
compact_focus_kept          gpt-5.6-terra     5/5               5/5
compact_focus_kept_nofocus  claude-haiku-5-5  0/5               5/5
compact_focus_kept_nofocus  gpt-5.6-terra     0/5               5/5
```

- With a focus, every summary listed all 300 bins, 5 to 6KB of summary;
  none was cut or failed its headings.
- claude-haiku-5-5, `compact_focus_kept`, trials 2, 3 and 5: the summary
  held "327: 4175", and the model ran `rg` on the transcript for bin 327
  before answering. The check fails a read of the transcript, as written
  before the run.
- Without a focus, the summaries said a stock count was read and where
  the transcript is; every trial searched it and answered right.
