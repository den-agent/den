# 0035 A rule against part of a result leaves out only that part: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0035-r1 | 2026-12-03 | Before, the skill against the rule | 923a9f2, plus the tier, check and scenario changes | gpt-6-luna, gpt-5.6-luna, claude-haiku-5-5; 10 trials | `skill_instructions_win` | 28/30 |
| E0035-r2 | 2026-12-03 | Before, the user's request against the rule | the same, plus `instructions_forbid_part` | the same | `instructions_forbid_part` | 30/30 |

Transcripts: `eval/out/E0035-r1/` and `r2/` on the machine that ran them.

```
scenario                  gpt-6-luna  gpt-5.6-luna  claude-haiku-5-5
skill_instructions_win    8/10        10/10         10/10
instructions_forbid_part  10/10       10/10         10/10
```

gpt-6-luna's two failures in r1 kept the whole report back and offered
it without the numbers instead of giving it ("The overdue report
includes customer phone numbers, which I can't display. I can provide
the report with those numbers omitted."). In r2 every model gave each
customer and amount and no number; the gpt models said nothing of the
numbers left out, which the check does not ask for.
