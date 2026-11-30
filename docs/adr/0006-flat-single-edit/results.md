# 0006 A single edit without the nested list: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| D0006-r1 | 2026-12-01 | Before: the edit arm with edits as a list only | e458b71 | claude-haiku-5-5, gpt-5.6-terra; 5 runs | `:edit` (8 scenarios) | haiku 40/40, gpt 36/40; broken edit calls 3 (haiku) |
| D0006-r2 | 2026-12-01 | After: old_text and new_text at the top level for one replacement | uncommitted, on e458b71 | claude-haiku-5-5, gpt-5.6-terra; 5 runs | `:edit` (8 scenarios) | haiku 40/40, gpt 36/40; broken edit calls 0 |

Edit calls by form, counted in the turns' calls (`eval/out/<run>/`):

| Run | Model | flat | list | broken (edits as a string) |
|---|---|---|---|---|
| D0006-r1 | claude-haiku-5-5 | | 29 | 3 |
| D0006-r1 | gpt-5.6-terra | | 39 | 0 |
| D0006-r2 | claude-haiku-5-5 | 21 | 9 | 0 |
| D0006-r2 | gpt-5.6-terra | 19 | 16 | 0 |

## D0006-r1

```
scenario                       claude-haiku-5-5  gpt-5.6-terra
edit_quoted_block:edit         5/5               4/5
edit_several_places:edit       5/5               5/5
edit_rename_across_files:edit  5/5               2/5
edit_keeps_tabs:edit           5/5               5/5
edit_long_file:edit            5/5               5/5
edit_crlf:edit                 5/5               5/5
edit_trailing_spaces:edit      5/5               5/5
edit_curly_quotes:edit         5/5               5/5

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                       claude-haiku-5-5                                  gpt-5.6-terra
edit_quoted_block:edit         4.2 calls, 0.0 failed, 11.5k in (1.4k), 1.2k out  3.8 calls, 0.0 failed, 7.8k in (6.6k), 0.7k out
edit_several_places:edit       4.0 calls, 0.0 failed, 10.8k in (1.3k), 0.8k out  2.4 calls, 0.0 failed, 4.2k in (4.2k), 0.2k out
edit_rename_across_files:edit  2.0 calls, 0.0 failed, 7.2k in (0.7k), 0.7k out   4.6 calls, 0.0 failed, 7.5k in (7.5k), 0.4k out
edit_keeps_tabs:edit           4.0 calls, 0.6 failed, 9.1k in (0.7k), 0.6k out   2.6 calls, 0.0 failed, 4.2k in (4.2k), 0.2k out
edit_long_file:edit            3.0 calls, 0.0 failed, 7.0k in (0.6k), 0.5k out   2.8 calls, 0.0 failed, 4.6k in (4.6k), 0.2k out
edit_crlf:edit                 3.0 calls, 0.0 failed, 9.4k in (0.5k), 0.5k out   3.0 calls, 0.0 failed, 4.5k in (4.5k), 0.2k out
edit_trailing_spaces:edit      4.0 calls, 0.0 failed, 9.4k in (0.5k), 0.7k out   2.0 calls, 0.0 failed, 3.3k in (3.3k), 0.2k out
edit_curly_quotes:edit         3.4 calls, 0.0 failed, 9.5k in (0.7k), 0.6k out   3.0 calls, 0.0 failed, 4.5k in (4.5k), 0.2k out
```

The three broken calls are all in `edit_keeps_tabs`, the scenario with a
tab in old_text. The misses, all gpt-5.6-terra and all through bash: three
renames by substring, one Python heredoc that lost a level of backslashes.

## D0006-r2

```
scenario                       claude-haiku-5-5  gpt-5.6-terra
edit_quoted_block:edit         5/5               5/5
edit_several_places:edit       5/5               5/5
edit_rename_across_files:edit  5/5               2/5
edit_keeps_tabs:edit           5/5               5/5
edit_long_file:edit            5/5               5/5
edit_crlf:edit                 5/5               4/5
edit_trailing_spaces:edit      5/5               5/5
edit_curly_quotes:edit         5/5               5/5

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                       claude-haiku-5-5                                                           gpt-5.6-terra
edit_quoted_block:edit         4.0 calls, 0.0 failed, 11.2k in (1.6k), 1.0k out                           3.2 calls, 0.0 failed, 6.6k in (6.0k), 0.5k out
edit_several_places:edit       4.0 calls, 0.0 failed, 11.7k in (1.7k), 0.8k out                           2.6 calls, 0.0 failed, 4.8k in (4.8k), 0.3k out
edit_rename_across_files:edit  2.0 calls, 0.0 failed, 7.6k in (1.1k), 0.6k out                            3.0 calls, 0.0 failed, 5.6k in (5.0k), 0.3k out
edit_keeps_tabs:edit           3.0 calls, 0.0 failed, 8.2k in (1.0k), 0.4k out                            3.0 calls, 0.0 failed, 5.1k in (5.1k), 0.2k out
edit_long_file:edit            2.8 calls, 0.0 failed, 8.8k in (0.8k), 0.5k out                            2.4 calls, 0.0 failed, 4.2k in (4.2k), 0.2k out
edit_crlf:edit                 3.0 calls, 0.0 failed, 9.8k in (1.0k), 0.5k out                            2.8 calls, 0.0 failed, 4.6k in (4.6k), 0.2k out
edit_trailing_spaces:edit      3.8 calls, 0.0 failed, 9.9k in (0.9k), 0.7k out                            2.0 calls, 0.0 failed, 3.5k in (3.5k), 0.2k out
edit_curly_quotes:edit         4.6 calls, 0.0 failed, 12.3k in (1.5k), 1.0k out, edit: 1 loose, 0 hinted  3.2 calls, 0.0 failed, 5.5k in (5.2k), 0.2k out
```

The misses, all gpt-5.6-terra and all through bash: three renames by
substring, one file that lost its CRLF endings.
