# 0004 Several replacements in one edit call: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| D0004-r1 | 2026-11-30 | The edit arm with a list of replacements per call | uncommitted, on c43bc1c | claude-haiku-5-5, gpt-5.6-terra; 3 runs | `:edit` (5 scenarios) | 29/30; several places: 3.7 and 3.0 calls, against 7.0 and 6.0 in D0003-r1 |

## D0004-r1

```
scenario                       claude-haiku-5-5  gpt-5.6-terra
edit_quoted_block:edit         3/3               3/3
edit_several_places:edit       3/3               3/3
edit_rename_across_files:edit  3/3               2/3
edit_keeps_tabs:edit           3/3               3/3
edit_long_file:edit            3/3               3/3

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens
scenario                       claude-haiku-5-5                                  gpt-5.6-terra
edit_quoted_block:edit         4.3 calls, 0.0 failed, 11.7k in (2.1k), 1.2k out  3.0 calls, 0.0 failed, 7.5k in (6.2k), 0.7k out
edit_several_places:edit       3.7 calls, 0.0 failed, 9.8k in (1.9k), 0.8k out   3.0 calls, 0.0 failed, 5.2k in (5.2k), 0.3k out
edit_rename_across_files:edit  2.0 calls, 0.0 failed, 7.2k in (1.4k), 0.6k out   4.7 calls, 0.0 failed, 7.7k in (7.7k), 0.3k out
edit_keeps_tabs:edit           3.7 calls, 0.3 failed, 8.8k in (1.4k), 0.5k out   3.0 calls, 0.0 failed, 4.8k in (4.8k), 0.2k out
edit_long_file:edit            3.3 calls, 0.0 failed, 7.8k in (1.4k), 0.5k out   3.0 calls, 0.0 failed, 4.7k in (4.7k), 0.2k out
```

- `edit_several_places`: every run made one edit call with four or five
  replacements.
- The miss, `edit_rename_across_files:edit` run 2 on gpt-5.6-terra: the
  rename went through bash with `str.replace`, as in D0003-r1, and also
  renamed `get_user_count` and `get_username`.
- The failed call, `edit_keeps_tabs:edit` on claude-haiku-5-5:
  `"edits": "[{\"old_text\">test:\n\tgo test ./...\n"}`, a broken JSON
  string. The next call worked.

Outputs not kept.
