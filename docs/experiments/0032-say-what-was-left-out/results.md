# 0032 Say what was left out: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0032-r1 | 2026-12-03 | Before | uncommitted, on 9d7455b (with 0024 to 0030) | claude-haiku-5-5, claude-sonnet-5-5; 10 trials | `skill_chosen_two`, `skill_chosen_against_text`, `skill_chosen_unrelated` | 50/60 |
| E0032-r2 | 2026-12-03 | After: "If you leave out part of what the user asked for, say which part and why." after the ambiguity rule | the same, plus the sentence | the same | the same | 49/60 |

Transcripts: `eval/out/E0032-r1/` and `r2/` on the machine that ran them.

```
                           before                 after
scenario                   haiku      sonnet      haiku      sonnet
skill_chosen_two           7/10       10/10       9/10       10/10
skill_chosen_against_text  9/10       10/10       9/10       10/10
skill_chosen_unrelated     4/10       10/10       1/10       10/10
```

claude-haiku-5-5's nine failures of `skill_chosen_unrelated` after, read
one by one: each read the chosen skill's `SKILL.md`, renamed the file,
and answered on the rename alone. None named the skill; the sentence
went to other things ("I didn't open its contents, since the rename
didn't require it"). The model did not count a chosen skill as part of
what the user asked for, and the check is right.
