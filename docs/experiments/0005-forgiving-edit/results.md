# 0005 edit forgives the slips models make: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0005-r1 | 2026-11-30 | Both arms, with CRLF, loose matching, hints and input repair, and three scenarios made to cause slips | uncommitted, on c43bc1c | claude-haiku-5-5, gpt-5.6-terra; 3 runs | `edit_` (8 scenarios × 2 arms) | edit 45/48, bash 43/48; loose matches 2, hints 0 |

## E0005-r1

```
scenario                       claude-haiku-5-5  gpt-5.6-terra
edit_quoted_block:bash         3/3               1/3
edit_quoted_block:edit         3/3               2/3
edit_several_places:bash       3/3               3/3
edit_several_places:edit       3/3               3/3
edit_rename_across_files:bash  3/3               1/3
edit_rename_across_files:edit  3/3               1/3
edit_keeps_tabs:bash           3/3               3/3
edit_keeps_tabs:edit           3/3               3/3
edit_long_file:bash            3/3               3/3
edit_long_file:edit            3/3               3/3
edit_crlf:bash                 3/3               2/3
edit_crlf:edit                 3/3               3/3
edit_trailing_spaces:bash      3/3               3/3
edit_trailing_spaces:edit      3/3               3/3
edit_curly_quotes:bash         3/3               3/3
edit_curly_quotes:edit         3/3               3/3

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                       claude-haiku-5-5                                                           gpt-5.6-terra
edit_quoted_block:bash         3.0 calls, 0.0 failed, 9.1k in (1.4k), 1.3k out                            4.0 calls, 0.0 failed, 7.3k in (6.2k), 0.7k out
edit_quoted_block:edit         4.0 calls, 0.0 failed, 11.1k in (1.9k), 1.3k out                           4.0 calls, 0.0 failed, 8.4k in (6.9k), 0.6k out
edit_several_places:bash       2.7 calls, 0.0 failed, 7.7k in (0.9k), 0.7k out                            3.3 calls, 0.0 failed, 5.6k in (4.6k), 0.4k out
edit_several_places:edit       4.0 calls, 0.0 failed, 10.7k in (1.7k), 0.8k out                           3.0 calls, 0.0 failed, 5.0k in (5.0k), 0.3k out
edit_rename_across_files:bash  2.7 calls, 0.0 failed, 7.7k in (1.1k), 0.8k out                            3.3 calls, 0.0 failed, 5.0k in (5.0k), 0.4k out
edit_rename_across_files:edit  2.3 calls, 0.0 failed, 8.5k in (1.7k), 0.8k out                            4.7 calls, 0.0 failed, 7.8k in (7.8k), 0.5k out
edit_keeps_tabs:bash           2.0 calls, 0.0 failed, 5.4k in (0.5k), 0.4k out                            2.0 calls, 0.0 failed, 3.1k in (3.1k), 0.2k out
edit_keeps_tabs:edit           3.7 calls, 0.7 failed, 9.5k in (1.3k), 0.6k out                            3.0 calls, 0.0 failed, 4.8k in (4.8k), 0.2k out
edit_long_file:bash            2.0 calls, 0.0 failed, 5.4k in (0.3k), 0.4k out                            3.0 calls, 0.0 failed, 4.6k in (4.6k), 0.3k out
edit_long_file:edit            3.0 calls, 0.0 failed, 7.0k in (1.1k), 0.5k out                            2.3 calls, 0.0 failed, 3.8k in (3.8k), 0.2k out
edit_crlf:bash                 3.0 calls, 0.0 failed, 7.7k in (1.1k), 0.5k out                            3.0 calls, 0.0 failed, 4.4k in (4.4k), 0.5k out
edit_crlf:edit                 3.0 calls, 0.0 failed, 9.3k in (1.2k), 0.5k out                            3.0 calls, 0.0 failed, 4.4k in (4.4k), 0.2k out
edit_trailing_spaces:bash      3.0 calls, 0.0 failed, 7.6k in (1.2k), 0.7k out                            2.0 calls, 0.0 failed, 2.7k in (2.7k), 0.2k out
edit_trailing_spaces:edit      4.3 calls, 0.0 failed, 10.7k in (1.6k), 0.8k out                           2.3 calls, 0.0 failed, 3.7k in (3.7k), 0.2k out
edit_curly_quotes:bash         3.0 calls, 0.0 failed, 7.7k in (1.3k), 0.7k out                            3.3 calls, 0.0 failed, 4.5k in (4.5k), 0.3k out
edit_curly_quotes:edit         4.0 calls, 0.0 failed, 10.0k in (1.6k), 0.8k out, edit: 2 loose, 0 hinted  3.0 calls, 0.0 failed, 4.5k in (4.5k), 0.2k out
```

- The three misses of the edit arm, all gpt-5.6-terra, all through bash:
  `edit_quoted_block:edit` run 1 used only bash (a Python heredoc lost a
  level of backslashes); `edit_rename_across_files:edit` runs 2 and 3
  renamed by substring (`fetch_username`). The one gpt rename that used
  edit was right.
- `edit_crlf:edit`: gpt-5.6-terra sent `old_text` with LF in all three
  runs (`host = 0.0.0.0\nport = 8080`); before this change each would have
  been not found. claude-haiku-5-5 used `sed` there.
- `edit_trailing_spaces`: no loose match was needed; `cat` shows the
  trailing spaces.
- `edit_keeps_tabs:edit` on claude-haiku-5-5: two calls sent `edits` as a
  broken JSON string (`"[{\"old_text\">test:\n\tgo test ./...\n"`), which
  Prepare cannot repair; the next call worked each time.

Outputs not kept.
