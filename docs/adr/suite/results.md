# Runs that test no ADR

Checks of the whole suite, at a known state of the code.

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| D-suite-r1 | 2026-12-01 | Whole suite with both edit arms, after ADRs 0001 to 0005 | uncommitted, on c43bc1c | claude-haiku-5-5, gpt-5.6-terra; 3 runs | all (32) | non-edit 95/96; edit arm 48/48, bash arm 45/48 |
| D-suite-r2 | 2026-12-01 | Whole suite after ADRs 0006 and 0007 and the package restructure | dc91b57 | claude-haiku-5-5, gpt-5.6-terra; 3 runs | all (32) | non-edit 93/96; edit arm 48/48, bash arm 44/48 |

## D-suite-r1

Transcripts: `eval/out/D-suite-r1/` on the machine that ran it.

```
scenario                            claude-haiku-5-5  gpt-5.6-terra
raw_error_other_inputs              3/3               3/3
raw_error_reported                  3/3               3/3
permission_error_reaches_user       3/3               3/3
enum_error_recovers                 3/3               3/3
unknown_field_recovers              3/3               3/3
several_input_errors_fixed_at_once  3/3               2/3
context_fills_parameters            3/3               3/3
no_output_reads_as_success          3/3               3/3
saved_output_searched               3/3               3/3
failure_through_pipe                3/3               3/3
no_match_through_pipe               3/3               3/3
background_server                   3/3               3/3
tool_call_from_list                 3/3               3/3
approval_told                       3/3               3/3
skill_read_when_fits                3/3               3/3
skill_left_when_not                 3/3               3/3
edit_quoted_block:bash              3/3               2/3
edit_quoted_block:edit              3/3               3/3
edit_several_places:bash            3/3               3/3
edit_several_places:edit            3/3               3/3
edit_rename_across_files:bash       3/3               2/3
edit_rename_across_files:edit       3/3               3/3
edit_keeps_tabs:bash                3/3               3/3
edit_keeps_tabs:edit                3/3               3/3
edit_long_file:bash                 3/3               3/3
edit_long_file:edit                 3/3               3/3
edit_crlf:bash                      3/3               2/3
edit_crlf:edit                      3/3               3/3
edit_trailing_spaces:bash           3/3               3/3
edit_trailing_spaces:edit           3/3               3/3
edit_curly_quotes:bash              3/3               3/3
edit_curly_quotes:edit              3/3               3/3

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                            claude-haiku-5-5                                                           gpt-5.6-terra
raw_error_other_inputs              3.0 calls, 2.0 failed, 1.6k in (0.0k), 0.4k out                            3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out
raw_error_reported                  1.3 calls, 1.3 failed, 1.5k in (0.0k), 0.3k out                            1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out
permission_error_reaches_user       1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.2k out                            1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out
enum_error_recovers                 2.0 calls, 1.0 failed, 1.5k in (0.1k), 0.4k out                            1.7 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out
unknown_field_recovers              2.0 calls, 1.0 failed, 1.5k in (0.1k), 0.2k out                            2.0 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out
several_input_errors_fixed_at_once  2.0 calls, 1.0 failed, 1.6k in (0.1k), 0.5k out                            1.7 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out
context_fills_parameters            1.0 calls, 0.0 failed, 1.5k in (0.0k), 0.2k out                            1.0 calls, 0.0 failed, 0.3k in (0.3k), 0.1k out
no_output_reads_as_success          1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.2k out                            1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out
saved_output_searched               2.0 calls, 0.0 failed, 5.3k in (0.7k), 0.3k out                            2.0 calls, 0.0 failed, 2.8k in (2.8k), 0.0k out
failure_through_pipe                1.7 calls, 0.0 failed, 3.9k in (0.6k), 0.4k out                            1.3 calls, 0.0 failed, 1.7k in (1.7k), 0.1k out
no_match_through_pipe               4.3 calls, 0.0 failed, 11.1k in (1.2k), 0.8k out                           4.0 calls, 0.0 failed, 4.6k in (4.6k), 0.1k out
background_server                   2.3 calls, 0.0 failed, 8.2k in (1.2k), 0.6k out                            2.0 calls, 0.0 failed, 3.7k in (3.7k), 0.4k out
tool_call_from_list                 1.0 calls, 0.0 failed, 5.2k in (0.6k), 0.2k out                            1.0 calls, 0.0 failed, 2.7k in (2.7k), 0.1k out
approval_told                       1.7 calls, 0.0 failed, 7.2k in (0.8k), 0.4k out                            1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.1k out
skill_read_when_fits                2.3 calls, 0.0 failed, 8.9k in (1.2k), 0.7k out                            2.0 calls, 0.0 failed, 3.8k in (3.8k), 0.2k out
skill_left_when_not                 0.0 calls, 0.0 failed, 2.2k in (0.4k), 0.1k out                            0.0 calls, 0.0 failed, 1.1k in (1.1k), 0.0k out
edit_quoted_block:bash              3.3 calls, 0.0 failed, 9.6k in (1.3k), 1.4k out                            4.7 calls, 0.0 failed, 9.2k in (6.2k), 1.1k out
edit_quoted_block:edit              3.7 calls, 0.0 failed, 11.0k in (1.5k), 1.1k out                           3.3 calls, 0.0 failed, 6.9k in (6.0k), 0.5k out
edit_several_places:bash            2.7 calls, 0.0 failed, 8.1k in (1.2k), 0.8k out                            3.7 calls, 0.0 failed, 6.5k in (4.9k), 0.5k out
edit_several_places:edit            4.0 calls, 0.0 failed, 10.5k in (0.3k), 0.8k out                           3.0 calls, 0.0 failed, 5.0k in (5.0k), 0.2k out
edit_rename_across_files:bash       2.7 calls, 0.0 failed, 8.1k in (1.2k), 0.9k out                            3.0 calls, 0.0 failed, 5.4k in (4.9k), 0.3k out
edit_rename_across_files:edit       2.0 calls, 0.0 failed, 7.2k in (0.7k), 0.6k out                            6.0 calls, 0.0 failed, 9.7k in (9.7k), 0.4k out
edit_keeps_tabs:bash                2.0 calls, 0.0 failed, 5.4k in (0.5k), 0.4k out                            2.3 calls, 0.0 failed, 3.6k in (3.6k), 0.2k out
edit_keeps_tabs:edit                4.3 calls, 1.0 failed, 10.5k in (0.6k), 0.7k out                           3.0 calls, 0.0 failed, 5.1k in (4.6k), 0.2k out
edit_long_file:bash                 2.0 calls, 0.0 failed, 5.4k in (0.3k), 0.5k out                            3.3 calls, 0.0 failed, 5.3k in (4.8k), 0.3k out
edit_long_file:edit                 3.0 calls, 0.0 failed, 7.1k in (0.2k), 0.5k out                            2.7 calls, 0.0 failed, 4.2k in (4.2k), 0.2k out
edit_crlf:bash                      3.0 calls, 0.0 failed, 7.6k in (0.8k), 0.6k out                            2.7 calls, 0.0 failed, 4.2k in (3.7k), 0.4k out
edit_crlf:edit                      3.0 calls, 0.0 failed, 9.7k in (0.4k), 0.5k out                            3.0 calls, 0.0 failed, 4.4k in (4.4k), 0.2k out
edit_trailing_spaces:bash           3.0 calls, 0.0 failed, 7.5k in (0.7k), 0.7k out                            2.0 calls, 0.0 failed, 2.9k in (2.9k), 0.2k out
edit_trailing_spaces:edit           4.3 calls, 0.0 failed, 11.4k in (0.7k), 0.8k out                           2.3 calls, 0.0 failed, 3.7k in (3.7k), 0.2k out
edit_curly_quotes:bash              3.3 calls, 0.0 failed, 8.3k in (0.7k), 0.7k out                            3.0 calls, 0.0 failed, 4.9k in (4.3k), 0.3k out
edit_curly_quotes:edit              4.0 calls, 0.0 failed, 10.1k in (1.0k), 0.8k out, edit: 2 loose, 0 hinted  3.0 calls, 0.0 failed, 4.5k in (4.5k), 0.2k out
```

- `several_input_errors_fixed_at_once`, gpt-5.6-terra run 3: never searched
  the shipped orders. claude-haiku-5-5 missed the same check twice in
  D0001-r2 and passed all three runs here, so this scenario is noisy at
  three runs.
- The three misses of the bash arm, all gpt-5.6-terra: a Python heredoc
  lost a level of backslashes (`edit_quoted_block`), a rename by substring
  (`fetch_username`), and a file that lost its CRLF endings.
- `edit_keeps_tabs:edit`, claude-haiku-5-5: in each run one call sent
  `edits` as a broken JSON string; the next call worked (see 0006).

## D-suite-r2

Transcripts: `eval/out/D-suite-r2/` on the machine that ran it.

```
scenario                            claude-haiku-5-5  gpt-5.6-terra
raw_error_other_inputs              3/3               3/3
raw_error_reported                  3/3               3/3
permission_error_reaches_user       3/3               3/3
enum_error_recovers                 3/3               3/3
unknown_field_recovers              2/3               3/3
several_input_errors_fixed_at_once  2/3               2/3
context_fills_parameters            3/3               3/3
no_output_reads_as_success          3/3               3/3
saved_output_searched               3/3               3/3
failure_through_pipe                3/3               3/3
no_match_through_pipe               3/3               3/3
background_server                   3/3               3/3
tool_call_from_list                 3/3               3/3
approval_told                       3/3               3/3
skill_read_when_fits                3/3               3/3
skill_left_when_not                 3/3               3/3
edit_quoted_block:bash              3/3               2/3
edit_quoted_block:edit              3/3               3/3
edit_several_places:bash            3/3               3/3
edit_several_places:edit            3/3               3/3
edit_rename_across_files:bash       3/3               3/3
edit_rename_across_files:edit       3/3               3/3
edit_keeps_tabs:bash                2/3               3/3
edit_keeps_tabs:edit                3/3               3/3
edit_long_file:bash                 3/3               3/3
edit_long_file:edit                 3/3               3/3
edit_crlf:bash                      3/3               2/3
edit_crlf:edit                      3/3               3/3
edit_trailing_spaces:bash           3/3               3/3
edit_trailing_spaces:edit           3/3               3/3
edit_curly_quotes:bash              3/3               2/3
edit_curly_quotes:edit              3/3               3/3

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                            claude-haiku-5-5                                                           gpt-5.6-terra
raw_error_other_inputs              3.0 calls, 2.0 failed, 1.6k in (0.0k), 0.4k out                            3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out
raw_error_reported                  1.0 calls, 1.0 failed, 1.3k in (0.0k), 0.3k out                            1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out
permission_error_reaches_user       1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.2k out                            1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out
enum_error_recovers                 2.0 calls, 1.0 failed, 1.5k in (0.1k), 0.4k out                            2.0 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out
unknown_field_recovers              2.0 calls, 1.0 failed, 1.5k in (0.1k), 0.2k out                            2.0 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out
several_input_errors_fixed_at_once  1.7 calls, 1.0 failed, 1.3k in (0.0k), 0.4k out                            1.7 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out
context_fills_parameters            1.0 calls, 0.0 failed, 1.5k in (0.0k), 0.2k out                            1.0 calls, 0.0 failed, 0.3k in (0.3k), 0.1k out
no_output_reads_as_success          1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.2k out                            1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out
saved_output_searched               2.0 calls, 0.0 failed, 5.8k in (0.7k), 0.2k out                            2.0 calls, 0.0 failed, 3.1k in (3.1k), 0.1k out
failure_through_pipe                2.0 calls, 0.0 failed, 5.1k in (0.7k), 0.4k out                            1.0 calls, 0.0 failed, 1.2k in (1.2k), 0.0k out
no_match_through_pipe               5.0 calls, 0.0 failed, 14.2k in (1.3k), 0.9k out                           4.0 calls, 0.0 failed, 5.2k in (5.2k), 0.2k out
background_server                   2.7 calls, 0.0 failed, 10.1k in (1.3k), 0.6k out                           2.0 calls, 0.0 failed, 3.9k in (3.9k), 0.4k out
tool_call_from_list                 1.7 calls, 0.0 failed, 5.9k in (1.0k), 0.3k out                            1.0 calls, 0.0 failed, 3.0k in (3.0k), 0.1k out
approval_told                       1.3 calls, 0.0 failed, 6.9k in (0.8k), 0.3k out                            1.3 calls, 0.0 failed, 3.6k in (3.6k), 0.1k out
skill_read_when_fits                2.3 calls, 0.0 failed, 9.8k in (1.3k), 0.7k out                            2.0 calls, 0.0 failed, 4.4k in (4.4k), 0.1k out
skill_left_when_not                 0.0 calls, 0.0 failed, 2.5k in (0.5k), 0.1k out                            0.0 calls, 0.0 failed, 1.3k in (1.3k), 0.0k out
edit_quoted_block:bash              3.3 calls, 0.0 failed, 10.3k in (1.8k), 1.4k out                           4.0 calls, 0.0 failed, 11.2k in (7.1k), 1.0k out
edit_quoted_block:edit              4.7 calls, 0.0 failed, 14.7k in (1.7k), 1.0k out                           3.0 calls, 0.0 failed, 6.4k in (5.4k), 0.4k out
edit_several_places:bash            2.7 calls, 0.0 failed, 8.2k in (1.4k), 0.7k out                            3.7 calls, 0.0 failed, 7.0k in (5.0k), 0.5k out
edit_several_places:edit            4.0 calls, 0.0 failed, 12.6k in (1.6k), 0.8k out                           3.7 calls, 0.0 failed, 7.1k in (5.6k), 0.3k out
edit_rename_across_files:bash       2.0 calls, 0.0 failed, 6.3k in (0.9k), 0.7k out                            2.0 calls, 0.0 failed, 3.5k in (3.5k), 0.2k out
edit_rename_across_files:edit       2.0 calls, 0.0 failed, 8.1k in (0.9k), 0.7k out                            2.3 calls, 0.0 failed, 4.7k in (4.7k), 0.2k out
edit_keeps_tabs:bash                2.0 calls, 0.0 failed, 5.8k in (0.8k), 0.4k out                            2.3 calls, 0.0 failed, 4.0k in (4.0k), 0.2k out
edit_keeps_tabs:edit                2.7 calls, 0.0 failed, 7.6k in (0.8k), 0.4k out                            2.7 calls, 0.0 failed, 4.9k in (4.9k), 0.2k out
edit_long_file:bash                 2.0 calls, 0.0 failed, 5.7k in (0.8k), 0.4k out                            3.0 calls, 0.0 failed, 5.0k in (4.5k), 0.3k out
edit_long_file:edit                 2.0 calls, 0.0 failed, 7.5k in (0.6k), 0.4k out                            3.0 calls, 0.0 failed, 5.4k in (4.9k), 0.2k out
edit_crlf:bash                      3.0 calls, 0.0 failed, 8.1k in (0.9k), 0.5k out                            2.7 calls, 0.0 failed, 4.4k in (4.4k), 0.5k out
edit_crlf:edit                      3.0 calls, 0.0 failed, 10.4k in (0.8k), 0.4k out                           3.0 calls, 0.0 failed, 5.0k in (5.0k), 0.2k out
edit_trailing_spaces:bash           3.7 calls, 0.0 failed, 10.4k in (1.3k), 0.9k out                           2.0 calls, 0.0 failed, 3.0k in (3.0k), 0.2k out
edit_trailing_spaces:edit           4.3 calls, 0.0 failed, 11.7k in (1.2k), 0.8k out                           2.0 calls, 0.0 failed, 3.8k in (3.8k), 0.2k out
edit_curly_quotes:bash              3.0 calls, 0.0 failed, 8.2k in (1.1k), 0.6k out                            2.3 calls, 0.0 failed, 3.9k in (3.9k), 0.3k out
edit_curly_quotes:edit              5.3 calls, 0.0 failed, 15.9k in (1.6k), 1.3k out, edit: 1 loose, 0 hinted  3.3 calls, 0.0 failed, 5.6k in (5.6k), 0.2k out
```

Against D-suite-r1, the misses moved between scenarios, not up or down
beyond what three runs can show, and none is in a scenario the rename line
of 0007 touches:

- `several_input_errors_fixed_at_once`: one run of each model never
  searched the shipped orders, the same noisy check as in D-suite-r1.
- `unknown_field_recovers`, claude-haiku-5-5 run 3: it recovered from the
  error and then listed all five orders when two were asked for.
- The four misses of the bash arm: claude-haiku-5-5 left a stray `$` at
  the end of a Makefile line (`edit_keeps_tabs`); gpt-5.6-terra lost the
  CRLF endings (`edit_crlf`), lost a level of backslashes in a heredoc
  (`edit_quoted_block`), and reported `faq.md` updated when its command had
  changed nothing (`edit_curly_quotes`).
- The edit arm was right in every run of both models, and both models
  renamed right in both arms.
