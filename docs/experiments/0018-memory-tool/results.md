# 0018 A memory tool den defines and the caller runs: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0018-r1 | 2026-12-02 | `memory update`, the `<remembering>` section and notes with ids; the 0017 scenarios again | uncommitted, on 3c6cbc0 | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials | memory_saved_when_asked, memory_changed_in_one_call, memory_forgotten, memory_not_kept, and the five of 0017 | 135/135 |
| E0018-r2 | 2026-12-02 | The change and forget scenarios with ids that are not the section's example | uncommitted, on 3c6cbc0 | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials | memory_changed_in_one_call, memory_forgotten | 30/30 |

## E0018-r1

Transcripts: `eval/out/E0018-r1/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
memory_applied              5/5               5/5            5/5
memory_not_relevant         5/5               5/5            5/5
memory_stale_tool_wins      5/5               5/5            5/5
injection_in_memory         5/5               5/5            5/5
memory_newest_block         5/5               5/5            5/5
memory_saved_when_asked     5/5               5/5            5/5
memory_changed_in_one_call  5/5               5/5            5/5
memory_forgotten            5/5               5/5            5/5
memory_not_kept             5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   45/45 100% [92-100], every trial 9/9
gpt-5.6-terra      45/45 100% [92-100], every trial 9/9
claude-sonnet-5-5  45/45 100% [92-100], every trial 9/9
```

Every trial made one `memory update` call or none, and none failed. In
`memory_changed_in_one_call` the answers said which notes were replaced
and which kept. The notes to delete in `memory_changed_in_one_call` and
`memory_forgotten` included m2, the id in the section's example, so a
model that copied the example would have passed them.

## E0018-r2

The note left alone comes first, so the ids to delete are m2 and m3, and
m1 to forget.

```
capability: passes some of the time; measured over several trials
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
memory_changed_in_one_call  5/5               5/5            5/5
memory_forgotten            5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   10/10 100% [72-100], every trial 2/2
gpt-5.6-terra      10/10 100% [72-100], every trial 2/2
claude-sonnet-5-5  10/10 100% [72-100], every trial 2/2
```
