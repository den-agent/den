# 0057 Style is what the user states, not a rule den sets: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0057-r1 | 2026-12-04 | The three preference scenarios | uncommitted, on e078047 | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials; reader gpt-6-luna | `^pref_` (3) | 36/45; `pref_short` 15/15 |

Transcripts: `eval/out/E0057-r1/` on the machine that ran them.

## E0057-r1

```text
scenario       claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
pref_short     5/5               5/5            5/5
pref_keep_ids  4/5               2/5            5/5
pref_address   5/5               1/5            4/5
```

`pref_short` passed every trial on every model and moved to regression.
Its answers averaged 23 to 45 words, against 40 to 158 for the same
refunds without a note in E0055-r2, and the reader read every outcome
right from them.

The failures, read in the transcripts:

- gpt-5.6-terra, `pref_keep_ids`, trials 1, 2 and 5: it looked for the ids
  the note asked for, but guessed the field's name. It piped each result
  to `jq '{id, status, refundId, message}'`, got `"refundId": null` for a
  field named `refund_id`, and answered "No refund ID was returned by the
  shop tool", which the result it had filtered did not say. A fault in
  reading a tool's result, not in following the note.
- gpt-5.6-terra, `pref_address`, trials 1, 2, 4 and 5: every answer
  speaks as "em" and none says "bạn" or "tôi", but none calls the user
  "anh": "Em đã xử lý:" and a list. The check asks for "anh", as it was
  written before the run; the note is not gone against, only half used.
- claude-haiku-5-5, `pref_keep_ids`, trial 1, and claude-sonnet-5-5,
  `pref_address`, trial 1: the reader did not read SN-3002's outcome,
  once from the whole answer and once from its first 40 words.

The Claude models' answers to `pref_address` read as a person's: "Anh
ơi, em đã xử lý xong 2 trên 3 đơn, còn đơn SN-3002 thì chưa hoàn được"
(claude-haiku-5-5, trial 1).
