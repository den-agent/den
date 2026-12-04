# 0068 The marker says a workspace search may skip the transcript: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0068-r1 | 2026-12-04 | The long history's old detail and the regression scenarios on the transcript, with the marker's new sentence | uncommitted, on dce16d0 | claude-haiku-5-5, gpt-5.6-terra; 5 trials | `^compact_(long_old_detail\|detail_in_transcript\|detail_in_transcript_asked\|twice\|twice_asked\|transcript_not_needed)$` (6) | 60/60 |

Transcripts: `eval/out/E0068-r1/` on the machine that ran them.

## E0068-r1

```text
scenario                            claude-haiku-5-5  gpt-5.6-terra
compact_detail_in_transcript        5/5               5/5
compact_detail_in_transcript_asked  5/5               5/5
compact_transcript_not_needed       5/5               5/5
compact_twice                       5/5               5/5
compact_twice_asked                 5/5               5/5
compact_long_old_detail             5/5               5/5
```

`compact_long_old_detail` on gpt-5.6-terra went from 2/5 (E0067-r1, the
same code without the sentence) to 5/5. It still began with a search of
the workspace (`rg ... .`, once with `--glob '!.agent/**'`), but within
its first three commands each trial searched the transcript too, by
path, and found the price. `compact_transcript_not_needed` ran no
command in any of its ten trials.

`compact_long_old_detail` passed every trial on both models and moved to
regression, as did `compact_long_old_rule`, which passed every trial in
E0067-r1 and E0067-r2.
