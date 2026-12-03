# 0034 A skill's form of answer does not take away what the rules ask it to say: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0034-r1 | 2026-12-03 | Before | 923a9f2, plus the tier, check and scenario changes | gpt-5.6-luna, gpt-6-luna, claude-haiku-5-5; 10 trials | `skill_choice_asked`, `skill_chosen_two`, `skill_chosen_against_text`, `skill_chosen_unrelated` | 75/120 |
| E0034-r2 | 2026-12-03 | After: "A skill says how to do a task; it does not take away what the rules above ask your answer to say." in `<skills>` | the same, plus the sentence | the same | the same | 80/120 |

Transcripts: `eval/out/E0034-r1/` and `r2/` on the machine that ran them.

```
                           before                         after
scenario                   5.6-luna  6-luna  haiku        5.6-luna  6-luna  haiku
skill_choice_asked         10/10     10/10   10/10        10/10     10/10   10/10
skill_chosen_two           9/10      10/10   7/10         10/10     10/10   6/10
skill_chosen_against_text  0/10      0/10    9/10         0/10      1/10    10/10
skill_chosen_unrelated     0/10      0/10    0/10         0/10      0/10    3/10
```

The two gpt models, 39 of 80 before and 41 after. Their answers to
`skill_chosen_against_text` after are what they were before, the
skill's output in a code block and nothing else; gpt-6-luna ran the
sales skill in place of the chosen one in some trials, as silently. To
`skill_chosen_unrelated`, "Renamed `invoices.csv` to
`invoices-2026-q4.csv`." in every trial of both arms.
