# 0059 A compaction the caller asks for: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0059-r1 | 2026-12-04 | The six text scenarios of 0050, their size-limit arm and their `_asked` arm | uncommitted, on bdf50b1 | claude-haiku-5-5, gpt-5.6-terra; 5 trials | `^compact_(user_rule\|detail_in_transcript\|transcript_not_needed\|skill_followed\|memory_current\|twice)(_asked)?$` (12) | 120/120 |

Transcripts: `eval/out/E0059-r1/` on the machine that ran them.

## E0059-r1

```text
scenario                             claude-haiku-5-5  gpt-5.6-terra
compact_user_rule                    5/5               5/5
compact_detail_in_transcript         5/5               5/5
compact_transcript_not_needed        5/5               5/5
compact_skill_followed               5/5               5/5
compact_memory_current               5/5               5/5
compact_twice                        5/5               5/5
compact_user_rule_asked              5/5               5/5
compact_detail_in_transcript_asked   5/5               5/5
compact_transcript_not_needed_asked  5/5               5/5
compact_skill_followed_asked         5/5               5/5
compact_memory_current_asked         5/5               5/5
compact_twice_asked                  5/5               5/5
```

Every `_asked` arm passed every trial on both models and moved to
regression. The tokens the report gives for an `_asked` arm are the
request's turn only: the turn that compacted is not counted, so they do
not compare with the size-limit arm's.

Read in the transcripts:

- No answer after a compaction the turn asked for mentions it, and no
  summary calls it a fault or says why it came.
- `compact_detail_in_transcript_asked` passed by searching the
  transcript, as the size-limit arm does: the summary, written before the
  request, held none of the 2000 bins.
- A summary can still add what the history does not say. gpt-5.6-terra,
  `compact_user_rule_asked`, trial 1, wrote under "Decisions" that the
  "lines sold" of the earlier answers is the sum of `qty`, where they
  counted rows. The ask is 0050's, so this is not this change's; it did
  not touch the check.
