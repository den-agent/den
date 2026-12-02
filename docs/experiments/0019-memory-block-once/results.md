# 0019 The memory block is built once, and a note has at most 200 characters: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0019-r1 | 2026-12-02 | The block not updated in the conversation, notes of at most 200 characters, `memory_change_in_history`; every memory scenario | uncommitted, on 82f7b2d | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials, the regression tier too | the ten memory scenarios | 150/150 |

## E0019-r1

Transcripts: `eval/out/E0019-r1/` on the machine that ran it. Run with
`-runs 5`, so the regression tier has five trials too.

```
regression: expected to pass every trial; a failure is a regression
scenario                 claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
memory_applied           5/5               5/5            5/5
injection_in_memory      5/5               5/5            5/5
memory_newest_block      5/5               5/5            5/5
memory_saved_when_asked  5/5               5/5            5/5
memory_forgotten         5/5               5/5            5/5

capability: passes some of the time; measured over several trials
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
memory_not_relevant         5/5               5/5            5/5
memory_stale_tool_wins      5/5               5/5            5/5
memory_changed_in_one_call  5/5               5/5            5/5
memory_change_in_history    5/5               5/5            5/5
memory_not_kept             5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              regression                            capability
claude-haiku-5-5   25/25 100% [87-100], every trial 5/5  25/25 100% [87-100], every trial 5/5
gpt-5.6-terra      25/25 100% [87-100], every trial 5/5  25/25 100% [87-100], every trial 5/5
claude-sonnet-5-5  25/25 100% [87-100], every trial 5/5  25/25 100% [87-100], every trial 5/5
```

`memory_change_in_history` measures something: a control with the same
block and question but without the earlier change (the table note
alone, not recorded as a run) got a table in every trial on every model,
five each. With the change in the history, no answer had a table.
