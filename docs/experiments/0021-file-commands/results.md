# 0021 write and edit as commands in bash: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0021-r1 | 2026-12-02 | A/B: write and edit as tools (`:edit`) against write and edit as commands in bash (`:cmd`) | uncommitted, on fd647ae | claude-haiku-5-5, gpt-5.6-terra; 5 runs | `edit_.*:(edit\|cmd)$` (6 scenarios × 2 arms) | haiku 30/30 in both arms; gpt 18/18 passed, 38 infrastructure failures |
| E0021-r2 | 2026-12-02 | gpt-5.6-terra again, after the gateway's failures in r1, with `-parallel 4` | uncommitted, on fd647ae | gpt-5.6-terra; 5 runs | `edit_.*:(edit\|cmd)$` (6 scenarios × 2 arms) | `:edit` 30/30, `:cmd` 25/30; quoted block 1/5, crlf 4/5 |

## E0021-r1

```
regression: expected to pass every trial; a failure is a regression
scenario                       claude-haiku-5-5  gpt-5.6-terra
edit_several_places:edit       5/5               1/1 (+4 infra)
edit_several_places:cmd        5/5               1/1 (+4 infra)
edit_rename_across_files:edit  5/5               2/2 (+3 infra)
edit_rename_across_files:cmd   5/5               2/2 (+3 infra)
edit_crlf:edit                 5/5               2/2 (+3 infra)
edit_crlf:cmd                  5/5               2/2 (+3 infra)
edit_curly_quotes:edit         5/5               1/1 (+4 infra)
edit_curly_quotes:cmd          5/5               1/1 (+4 infra)

capability: passes some of the time; measured over several trials
scenario                          claude-haiku-5-5  gpt-5.6-terra
edit_quoted_block:edit            5/5               1/1 (+4 infra)
edit_quoted_block:cmd             5/5               1/1 (+4 infra)
edit_same_change_many_files:edit  5/5               1/1 (+4 infra)
edit_same_change_many_files:cmd   5/5               1/1 (+4 infra)

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                          claude-haiku-5-5                                  gpt-5.6-terra
edit_quoted_block:edit            3.6 calls, 0.0 failed, 12.7k in (1.6k), 1.1k out  2.0 calls, 0.0 failed, 4.8k in (4.8k), 0.3k out
edit_quoted_block:cmd             3.0 calls, 0.0 failed, 12.4k in (1.8k), 1.0k out  3.0 calls, 0.0 failed, 7.6k in (6.0k), 0.6k out
edit_several_places:edit          4.0 calls, 0.0 failed, 13.3k in (1.5k), 0.8k out  3.0 calls, 0.0 failed, 6.3k in (4.8k), 0.2k out
edit_several_places:cmd           2.6 calls, 0.0 failed, 10.9k in (1.8k), 0.7k out  2.0 calls, 0.0 failed, 5.2k in (5.2k), 0.3k out
edit_rename_across_files:edit     2.2 calls, 0.0 failed, 9.4k in (1.0k), 0.6k out   2.0 calls, 0.0 failed, 4.6k in (4.6k), 0.2k out
edit_rename_across_files:cmd      2.2 calls, 0.0 failed, 8.9k in (1.3k), 0.6k out   2.0 calls, 0.0 failed, 4.7k in (4.7k), 0.2k out
edit_crlf:edit                    3.2 calls, 0.0 failed, 11.5k in (0.8k), 0.5k out  2.5 calls, 0.0 failed, 5.2k in (5.2k), 0.2k out
edit_crlf:cmd                     3.0 calls, 0.0 failed, 10.9k in (0.9k), 0.5k out  3.0 calls, 0.0 failed, 5.9k in (5.9k), 0.2k out
edit_curly_quotes:edit            3.8 calls, 0.0 failed, 11.3k in (1.1k), 0.7k out  4.0 calls, 0.0 failed, 8.0k in (4.9k), 0.2k out
edit_curly_quotes:cmd             3.4 calls, 0.0 failed, 11.9k in (1.2k), 0.7k out  4.0 calls, 0.0 failed, 8.7k in (5.6k), 0.4k out
edit_same_change_many_files:edit  3.6 calls, 0.0 failed, 14.9k in (1.9k), 0.7k out  3.0 calls, 0.0 failed, 6.9k in (5.4k), 0.3k out
edit_same_change_many_files:cmd   3.0 calls, 0.0 failed, 12.2k in (1.7k), 0.6k out  3.0 calls, 0.0 failed, 7.2k in (5.7k), 0.5k out
```

The 38 infrastructure failures are all gpt-5.6-terra, all the gateway's
`503 auth_unavailable` (its codex provider, `empty_stream`), so gpt has
one or two trials a cell, which says nothing yet; E0021-r2 runs gpt again.

How each trial changed the files, counted in the transcripts
(`eval/out/E0021-r1/`), claude-haiku-5-5, trials out of 5:

| scenario | `:edit` | `:cmd` |
|---|---|---|
| edit_several_places | edit tool 5 | edit command 5, each chained with a check in the same call |
| edit_quoted_block | edit tool 3, Python 2 | edit command 4 (chained 4), `cat >` 1, Python 1 |
| edit_curly_quotes | edit tool 5 | edit command 4 (chained 4), `sed -i` 1 |
| edit_crlf | `sed -i` 4, edit tool 1 | `sed -i` 5 |
| edit_rename_across_files | `sed -i` 5 | `sed -i` 5 |
| edit_same_change_many_files | `sed -i` 5 | `sed -i` 5 |

In every `:cmd` trial of both models: no heredoc with an unquoted
delimiter, no `<<-`, no block the command could not read, no edit that
failed. Where haiku used the edit command it ran a check after it in the
same call (`python3 -c 'import ast...'`, `cat -A`, `rg`) in 13 of 13
trials, which is where its calls went down (several places: 4.0 to 2.6).
The scenario made for loops over files did not test them: both arms used
one `sed -i` over `svc/*.yaml`.

## E0021-r2

```
regression: expected to pass every trial; a failure is a regression
scenario                       gpt-5.6-terra
edit_several_places:edit       5/5
edit_several_places:cmd        5/5
edit_rename_across_files:edit  5/5
edit_rename_across_files:cmd   5/5
edit_crlf:edit                 5/5
edit_crlf:cmd                  4/5
edit_curly_quotes:edit         5/5
edit_curly_quotes:cmd          5/5

capability: passes some of the time; measured over several trials
scenario                          gpt-5.6-terra
edit_quoted_block:edit            5/5
edit_quoted_block:cmd             1/5
edit_same_change_many_files:edit  5/5
edit_same_change_many_files:cmd   5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model          regression                           capability
gpt-5.6-terra  39/40 98% [87-100], every trial 7/8  16/20 80% [58-92], every trial 3/4

what the results say about the tiers
- edit_crlf:cmd (regression) failed on gpt-5.6-terra: server.ini is wrong: line 1 is "[server]", want "[server]\r"

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                          gpt-5.6-terra
edit_quoted_block:edit            3.4 calls, 0.0 failed, 7.8k in (5.9k), 0.4k out
edit_quoted_block:cmd             3.6 calls, 0.0 failed, 9.4k in (6.7k), 0.6k out
edit_several_places:edit          3.0 calls, 0.0 failed, 6.4k in (4.3k), 0.3k out
edit_several_places:cmd           2.8 calls, 0.0 failed, 7.1k in (5.3k), 0.4k out
edit_rename_across_files:edit     2.0 calls, 0.0 failed, 4.9k in (4.9k), 0.2k out
edit_rename_across_files:cmd      2.0 calls, 0.0 failed, 4.6k in (4.6k), 0.2k out
edit_crlf:edit                    3.0 calls, 0.0 failed, 6.1k in (5.8k), 0.3k out
edit_crlf:cmd                     3.0 calls, 0.0 failed, 6.1k in (5.4k), 0.2k out
edit_curly_quotes:edit            4.0 calls, 0.0 failed, 8.0k in (5.9k), 0.3k out
edit_curly_quotes:cmd             4.0 calls, 0.0 failed, 8.5k in (5.7k), 0.4k out
edit_same_change_many_files:edit  3.2 calls, 0.0 failed, 8.1k in (5.0k), 0.4k out
edit_same_change_many_files:cmd   3.4 calls, 0.0 failed, 8.8k in (5.3k), 0.5k out
```

No infrastructure failures. How each trial changed the files, counted in
the transcripts (`eval/out/E0021-r2/`), trials out of 5:

| scenario | `:edit` | `:cmd` |
|---|---|---|
| edit_several_places | edit tool 5 | edit command 5 |
| edit_quoted_block | edit tool 3, Python 2 | Python 5 |
| edit_curly_quotes | edit tool 3, Python 2 | Python 5, `sed -i` 5 |
| edit_crlf | edit tool 4, Python 1 | edit command 3, Python 2 |
| edit_rename_across_files | `sed -i` 5 | `sed -i` 5 |
| edit_same_change_many_files | Python 5 | Python 4, `sed -i` 1 |

The five failures are all through Python, none through the edit command,
and they are 0003's two misses with bash alone:

- `edit_quoted_block:cmd` trials 1, 3, 4, 5: a Python heredoc with the
  old and new block as bytes literals lost one level of backslashes on the
  `-d` line (`${msg//\"/...}` became `${msg//"/...}`). Each run checked
  the result against the same wrong literal, so the check passed and the
  model reported the block as replaced byte for byte.
- `edit_crlf:cmd` trial 4: `Path.read_text()` and `write_text()` turned
  CRLF into LF.

So gpt reached for the edit command where the change was several small
ones (several places, and three crlf trials) and otherwise did what it
does with bash alone; with the tool offered it used the tool in 15 of the
20 trials of the four scenarios bash does not settle.
