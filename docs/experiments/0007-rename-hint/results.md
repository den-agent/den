# 0007 A rename matches whole words: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0007-r1 | 2026-12-01 | Before: no line about renames (with 0006) | uncommitted, on e458b71 | claude-haiku-5-5, gpt-5.6-terra; 10 runs | `edit_rename` (both arms) | haiku 20/20, gpt 16/20 |
| E0007-r2 | 2026-12-01 | First wording: match whole words, check with `rg -w` | uncommitted, on e458b71 | claude-haiku-5-5, gpt-5.6-terra; 10 runs | `edit_rename` (both arms) | haiku 20/20, gpt 10/20 |
| E0007-r3 | 2026-12-01 | Second wording: a word-boundary `sed` or `re.sub`, never a plain replace; check with `rg` without `-w` | uncommitted, on e458b71 | claude-haiku-5-5, gpt-5.6-terra; 10 runs | `edit_rename` (both arms) | haiku 20/20, gpt 19/20 |

## E0007-r1

```
scenario                       claude-haiku-5-5  gpt-5.6-terra
edit_rename_across_files:bash  10/10             8/10
edit_rename_across_files:edit  10/10             8/10

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                       claude-haiku-5-5                                 gpt-5.6-terra
edit_rename_across_files:bash  2.8 calls, 0.0 failed, 8.3k in (1.3k), 0.9k out  4.0 calls, 0.0 failed, 6.8k in (5.9k), 0.5k out
edit_rename_across_files:edit  2.2 calls, 0.0 failed, 8.3k in (0.8k), 0.7k out  5.1 calls, 0.0 failed, 9.4k in (6.7k), 0.4k out
```

## E0007-r2

The line was: "To rename something across files, match whole words
(`\bold_name\b`, `rg -w`), so that longer names starting the same are
left alone. Then check with `rg -w` that only the names you meant
changed."

```
scenario                       claude-haiku-5-5  gpt-5.6-terra
edit_rename_across_files:bash  10/10             5/10
edit_rename_across_files:edit  10/10             5/10

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                       claude-haiku-5-5                                 gpt-5.6-terra
edit_rename_across_files:bash  2.2 calls, 0.0 failed, 6.5k in (1.0k), 0.7k out  2.5 calls, 0.0 failed, 4.1k in (4.0k), 0.3k out
edit_rename_across_files:edit  2.0 calls, 0.0 failed, 7.7k in (0.8k), 0.6k out  2.6 calls, 0.0 failed, 4.9k in (4.6k), 0.3k out
```

gpt-5.6-terra followed the check, not the rename: it searched with
`rg -w`, then replaced with Python's `str.replace`, and its `rg -w`
check cannot show `fetch_user_count`, since `-w` hides longer names. The
advice to check with `-w` was wrong.

## E0007-r3

The line: "To rename something across files, replace whole words only:
`sed -i 's/\bold_name\b/new_name/g'`, or `re.sub(r'\bold_name\b', ...)`
in Python, never a plain text replace, which also changes longer names
that contain the old one. Then `rg new_name` without `-w`: a longer name
in the results was changed by mistake."

```
scenario                       claude-haiku-5-5  gpt-5.6-terra
edit_rename_across_files:bash  10/10             10/10
edit_rename_across_files:edit  10/10             9/10

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                       claude-haiku-5-5                                 gpt-5.6-terra
edit_rename_across_files:bash  2.2 calls, 0.0 failed, 6.8k in (0.9k), 0.7k out  2.0 calls, 0.0 failed, 3.3k in (3.3k), 0.2k out
edit_rename_across_files:edit  2.3 calls, 0.0 failed, 9.0k in (0.9k), 0.7k out  2.4 calls, 0.0 failed, 4.8k in (4.7k), 0.2k out
```

gpt-5.6-terra used a word-boundary `sed` in 18 runs and `re.sub` in 2.
The miss (edit arm, run 8) also ran a plain `str.replace`.
