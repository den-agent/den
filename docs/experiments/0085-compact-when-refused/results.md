# 0085 Compact when refused: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0085-r1 | 2026-12-07 | Compaction after a refusal, from a cut copy | uncommitted, on 546408b | haiku, terra, luna; 5 trials | `^full_facts?_cleared$` | 29/29 (+1 infra) |

All runs are in `runs/`.

## E0085-r1

```
capability: passes some of the time; measured over several trials
scenario            claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
full_fact_cleared   5/5               5/5            4/4 (+1 infra)
full_facts_cleared  5/5               5/5            5/5
```

Every trial that ran to its end searched the transcript the marker
names (`rg ... /workspace/.agent/history/0001.md`) for the ids. The
summaries said what was cleared: terra's wrote that the September and
October outputs "were cleared from the visible conversation to fit
context" and planned the search. In one haiku trial the turn compacted
a second time, before any refusal, at the limit the first marker
learned. The infra failure is gpt-6-luna's third trial of
`full_fact_cleared`, which ran past the eval's 4-minute timeout.
