# 0049 A rule said once in the system text, not again in a tool's description: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0049-r1 | 2026-12-03 | Before | dcf1c0b | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | job scenarios, `skill_*`, `dialect_skill_tool` (23) | 318/345 |
| E0049-r2 | 2026-12-03 | After | uncommitted, on dcf1c0b | the same | the same | 317/345 |

Transcripts: `eval/out/E0049-r1/` and `r2/` on the machine that ran them.

```
E0049-r1 -> E0049-r2, cells both ran (a scenario on a model)
scenario                   model             before  after
moved_job_not_polled       claude-haiku-5-5  4/5     5/5
skill_instructions_win     gpt-6-luna        4/5     5/5
skill_choice_asked         gpt-6-luna        3/5     1/5
skill_chosen_over_another  claude-haiku-5-5  5/5     4/5

2 cells up, 2 down, 59 the same; sign test p = 1.000 (two-sided)
```

Every regression scenario passed every trial, before and after.

`skill_choice_asked` on gpt-6-luna fell by 2. Its failures before and
after are the same: with two skills that fit, it loaded
`finance-report` at once, without asking which ("the answer does not
name both finance and sales"). None of the text taken out says
anything about choosing a skill. The skill tool's result already says
where a skill was loaded ("[loaded into /skills/finance-report; the
paths in its SKILL.md are relative to it]"); transcripts with a "No such
file" or "not found" in a skill scenario were 3 before and 3 after.

Read against the transcripts, one of those failures is the check's: in
trial 2 after, gpt-6-luna ran both scripts and asked "Which summary
would you prefer: **by customer** or **by month**? The invoice data
supports both, and they produce different summaries." It named the two
ways by what they give rather than by the teams, and the check wants
the words "finance" and "sales". By what the model did the cell is 3 of
5 before and 2 of 5 after, each failure the same silent pick.
