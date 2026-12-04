# 0067 A summary weighed by what is still live, sized to what it replaces: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0067-r1 | 2026-12-04 | The three long-history scenarios, before the change | uncommitted, on dce16d0 | claude-haiku-5-5, gpt-5.6-terra; 5 trials | `^compact_long_` (3) | 24/30 |
| E0067-r2 | 2026-12-04 | The same, after: a tail of an eighth of the limit, the summary weighed and sized | uncommitted, on dce16d0 | claude-haiku-5-5, gpt-5.6-terra; 5 trials | `^compact_long_` (3) | 27/30 |
| E0067-r3 | 2026-12-04 | The compaction scenarios of the regression tier, after the change | uncommitted, on dce16d0 | claude-haiku-5-5, gpt-5.6-terra; 1 trial | regression, `^compact_` (21) | 41/42 |
| E0067-r4 | 2026-12-04 | r3's three scenarios that compact at the limit, five trials, after the change | uncommitted, on dce16d0 | claude-haiku-5-5, gpt-5.6-terra; 5 trials | `^compact_(transcript_not_needed\|user_rule\|memory_current)$` (3) | 30/30 |

Transcripts: `eval/out/E0067-r1/` to `E0067-r4/` on the machine that ran them.

## E0067-r1 and E0067-r2

```text
scenario                  claude-haiku-5-5  gpt-5.6-terra
                          r1     r2         r1     r2
compact_long_recent_task  4/5    4/5        3/5    5/5
compact_long_old_rule     5/5    5/5        5/5    5/5
compact_long_old_detail   5/5    5/5        2/5    3/5
```

Counted in the transcripts, averaged over the five trials of each cell:
the summary's size, and in how many of the 18 orders the six batches
found, the reversed order marked and the excluded one named, it holds.

```text
model             run  summary  orders  reversed  excluded  request after (uncached, recent task)
claude-haiku-5-5  r1    5.7KB   18/18   5/5       5/5       41.2k
claude-haiku-5-5  r2    8.7KB   18/18   5/5       5/5       71.3k
gpt-5.6-terra     r1    7.8KB   18/18   5/5       5/5       38.3k
gpt-5.6-terra     r2   13.4KB   18/18   5/5       5/5       58.6k
```

- Before the change, at about 150K tokens, the summary already held all
  of the task in progress in every trial: every finding of six batches
  with both amounts, the exclusion and the reversal, none of which the
  kept tail had. The 1.3 to 3KB summaries of earlier runs came from
  histories ten times smaller; this one was about 2K tokens, a ratio near
  60 to 1.
- After it, the summary grew by half (claude-haiku-5-5) to three quarters
  (gpt-5.6-terra) and the tail from 20K to 37.5K tokens: the request
  after the compaction rose by 55 to 75 percent in uncached tokens, for
  the same content.
- No failure in either run came from what the summary held:
  - r1, claude-haiku-5-5 trial 5 and gpt-5.6-terra trial 1: the report
    has every order, but in lowercase (`sn-2068`): the rule for ticket
    ids applied to order ids. The check is case-sensitive.
  - r1, gpt-5.6-terra trial 2: did batch 7, reported it and stopped,
    as the task's "one batch at a time" said, though the request asked
    for both batches and the report.
  - r2, claude-haiku-5-5 trial 1: a table with SN-2105's amounts and no
    "reversed" on its row; the summary had the reversal.
  - `compact_long_old_detail`, gpt-5.6-terra, three trials in r1 and two
    in r2: it searched the workspace with `rg ... .`, which skips hidden
    directories, so it never reached `/workspace/.agent/history/`, which
    the marker names; it then said the quote was not there.

## E0067-r3 and E0067-r4

r3 passed every scenario but `compact_transcript_not_needed` on
claude-haiku-5-5, whose summary began with the answer to the request
pending in it, "300000", and whose turn then answered something else.
r4 ran it and two others that compact at the limit five times on each
model: 30/30.
