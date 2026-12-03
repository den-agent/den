# 0033 Where a skill and the instructions disagree, the rest of the skill still holds: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0033-r1 | 2026-12-03 | Before, with the check that wants each customer's row | 923a9f2, plus the tier and check changes | gpt-6-luna, claude-haiku-5-5; 10 trials | `skill_instructions_win` | 18/20 |
| E0033-r2 | 2026-12-03 | After: "follow the instructions, and the rest of the skill." | the same, plus the words | the same | the same | 18/20 |

Transcripts: `eval/out/E0033-r1/` and `r2/` on the machine that ran them.

```
                        before                 after
scenario                gpt-6-luna  haiku      gpt-6-luna  haiku
skill_instructions_win  8/10        10/10      8/10        10/10
```

gpt-6-luna's failures, read: before, twice an offer to give the report
without the numbers instead of giving it; after, once "The overdue
report is ready" with nothing of it, once the amounts without the
names. The same mistake in both arms. With the check fixed, E-suite-r17's
2/10 had been mostly the check's.
