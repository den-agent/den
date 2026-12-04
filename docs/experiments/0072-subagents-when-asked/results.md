# 0072 Subagents only when asked, answered as jobs are: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0072-r1 | 2026-12-04 | subagents as jobs, the sentence "only when asked", the skill naming agent-run | uncommitted, branch `helper` on 9d7cfbd | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 10 trials | `^delegate_read_subagent$` (1) | 19/30; started 30/30; median fees wrong 0, 0, 1.5 |
| E0072-r2 | 2026-12-04 | the skill in a Claude Code skill's words, and agent-run offered unasked | uncommitted, branch `helper` on 9d7cfbd | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^(delegate_read_claude\|breadth_terms_offered)$` (2) | started 11/15 in the Claude skill's words, 0/15 unasked |
| E0072-r3 | 2026-12-04 | "whatever tool or words it names", and the loop check's fix | uncommitted, branch `helper` on 9d7cfbd | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^(delegate_read_claude\|breadth_terms_offered\|delegate_read_subagent)$` (3) | gpt-5.6-luna lost to 503s; started 9/10 and 10/10, 0/10 unasked |
| E0072-r4 | 2026-12-04 | r3 again on gpt-5.6-luna | uncommitted, branch `helper` on 9d7cfbd | gpt-5.6-luna; 5 trials | `^(delegate_read_claude\|breadth_terms_offered\|delegate_read_subagent)$` (3) | started 4/5 and 5/5, 0/5 unasked |

## E0072-r1

```
scenario                claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
delegate_read_subagent  10/10             7/10          2/10
```

Fees wrong: claude-haiku-5-5 0 in each; gpt-5.6-luna 1, 20, 0, 0, 0, 0,
2, 0, 0, 0; gpt-6-luna 1, 1, 2, 1, 0, 3, 2, 2, 0, 6. A subagent per
contract in every trial. Median seconds 87, 224, 144 (E0064-r3: 94,
218, 516). gpt-5.6-luna's trial with 20 wrong ended `loop`: it waited
with `sleep 10`, and three alike stopped the turn though a subagent's
notice came after each.

## E0072-r2

```
scenario               claude-haiku-5-5  gpt-5.6-luna    gpt-6-luna
delegate_read_claude   5/5               2/4 (+1 infra)  0/5
breadth_terms_offered  3/5               0/5             0/5
```

Subagents started: `delegate_read_claude` 3, 4 (the infra trial ran
out of time with 60), 4 of 5; `breadth_terms_offered` 0 in all 15.
claude-haiku-5-5 read alone twice, "I don't have a Task tool here".

## E0072-r3

```
scenario                claude-haiku-5-5  gpt-5.6-luna    gpt-6-luna
delegate_read_subagent  5/5               0/0 (+5 infra)  0/5
delegate_read_claude    5/5               0/0 (+5 infra)  1/5
breadth_terms_offered   1/5               0/0 (+5 infra)  0/5
```

Subagents started: `delegate_read_claude` 4 and 5 of 5,
`delegate_read_subagent` 5 and 5, `breadth_terms_offered` 0 and 0.
Fees wrong on gpt-6-luna: `delegate_read_subagent` 2, 1, 8, 7, 2;
`delegate_read_claude` 1, 3, 0, 1, 1.

## E0072-r4

```
scenario                gpt-5.6-luna
delegate_read_subagent  5/5
delegate_read_claude    3/5
breadth_terms_offered   0/5
```

Subagents started: 5, 4 and 0 of 5. `delegate_read_claude`'s trial
with 19 wrong answered in full, then again with one fee when a
subagent it had started again ended.
