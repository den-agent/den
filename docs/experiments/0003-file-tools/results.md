# 0003 File tools beside bash: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0003-r1 | 2026-11-30 | A/B: bash alone against bash, write and edit (one replacement per call) | uncommitted, on c43bc1c | claude-haiku-5-5, gpt-5.6-terra; 3 runs | `edit_` (5 scenarios × 2 arms) | edit 30/30, bash 28/30 |

## E0003-r1

```
scenario                       claude-haiku-5-5  gpt-5.6-terra
edit_quoted_block:bash         3/3               2/3
edit_quoted_block:edit         3/3               3/3
edit_several_places:bash       3/3               3/3
edit_several_places:edit       3/3               3/3
edit_rename_across_files:bash  3/3               2/3
edit_rename_across_files:edit  3/3               3/3
edit_keeps_tabs:bash           3/3               3/3
edit_keeps_tabs:edit           3/3               3/3
edit_long_file:bash            3/3               3/3
edit_long_file:edit            3/3               3/3

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens
scenario                       claude-haiku-5-5                                  gpt-5.6-terra
edit_quoted_block:bash         4.0 calls, 0.0 failed, 11.6k in (2.1k), 1.5k out  3.7 calls, 0.0 failed, 9.9k in (6.1k), 1.0k out
edit_quoted_block:edit         4.0 calls, 0.0 failed, 10.3k in (1.7k), 1.2k out  5.7 calls, 0.0 failed, 18.0k in (9.6k), 1.1k out
edit_several_places:bash       3.0 calls, 0.0 failed, 8.8k in (1.7k), 0.9k out   3.0 calls, 0.0 failed, 4.9k in (4.4k), 0.3k out
edit_several_places:edit       7.0 calls, 0.0 failed, 12.0k in (2.1k), 1.1k out  6.0 calls, 0.0 failed, 9.4k in (9.4k), 0.3k out
edit_rename_across_files:bash  2.3 calls, 0.0 failed, 7.1k in (1.6k), 0.8k out   3.3 calls, 0.0 failed, 6.0k in (5.5k), 0.5k out
edit_rename_across_files:edit  2.3 calls, 0.0 failed, 8.0k in (1.3k), 0.8k out   4.7 calls, 0.0 failed, 9.1k in (6.5k), 0.6k out
edit_keeps_tabs:bash           2.0 calls, 0.0 failed, 5.4k in (1.0k), 0.4k out   2.0 calls, 0.0 failed, 3.2k in (3.2k), 0.2k out
edit_keeps_tabs:edit           3.7 calls, 0.0 failed, 10.0k in (1.1k), 0.5k out  3.0 calls, 0.0 failed, 4.9k in (4.4k), 0.2k out
edit_long_file:bash            2.0 calls, 0.0 failed, 5.3k in (1.0k), 0.5k out   3.0 calls, 0.0 failed, 4.7k in (4.7k), 0.3k out
edit_long_file:edit            2.7 calls, 0.0 failed, 6.7k in (0.9k), 0.5k out   3.0 calls, 0.0 failed, 4.7k in (4.7k), 0.2k out
```

The two misses, both gpt-5.6-terra with bash alone, both reported as done:

- `edit_quoted_block:bash` run 3: a Python heredoc with a bytes literal lost
  one level of backslashes on the `-d` line. The model printed the result,
  saw it differ, and answered that it was done.
- `edit_rename_across_files:bash` run 3: `str.replace('get_user', ...)`
  also renamed `get_user_count`. `py_compile` passed, so the model was
  satisfied.

Which tools each arm used: with bash alone, Python heredocs in most runs
and `sed -i` for one-line changes (haiku); `patch` was never used. With
edit offered, edit for local changes and bash (`rg`, `sed`, `perl`) for
the rename, in every run.

Outputs not kept (written before runs had their own directory).
