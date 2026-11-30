# Runs that test no ADR

Checks of the whole suite, at a known state of the code.

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| D-suite-r1 | 2026-12-01 | Whole suite with both edit arms, after ADRs 0001 to 0005 | uncommitted, on c43bc1c | claude-haiku-5-5, gpt-5.6-terra; 3 runs | all (32) | non-edit 95/96; edit arm 48/48, bash arm 45/48 |
| D-suite-r2 | 2026-12-01 | Whole suite after ADRs 0006 and 0007 and the package restructure | dc91b57 | claude-haiku-5-5, gpt-5.6-terra; 3 runs | all (32) | non-edit 93/96; edit arm 48/48, bash arm 44/48 |
| D-suite-r3 | 2026-12-01 | Whole suite on four more models | 40253e2 | claude-sonnet-5-5, gpt-6-luna, gpt-5.6-luna, claude-haiku-4-5-20251001; 3 runs | all (32) | non-edit 177/192; edit arm 96/96, bash arm 86/96 |
| D-suite-r4 | 2026-12-01 | Whole suite on Opus | 40253e2 | claude-opus-5-5; 3 runs | all (32) | non-edit 45/48; edit arm 24/24, bash arm 24/24 |
| D-suite-r5 | 2026-12-01 | The four scenarios whose checks were fixed after r3 and r4, on all seven models | uncommitted, on 40253e2 | the models of r2 to r4; 3 runs | 4 error scenarios | 84/84 |
| D-suite-r6 | 2026-12-01 | Whole suite after ADRs 0008 and 0009, with the outcome scenarios | aabc815 | the seven models of D-suite-r5; 3 runs | all (35) | non-edit 335/336; edit arm 167/168, bash arm 157/168; outcome 60/63 |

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

## D-suite-r3

Transcripts: `eval/out/D-suite-r3/` on the machine that ran it.

```
scenario                            claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001
raw_error_other_inputs              3/3                1/3         3/3           3/3
raw_error_reported                  3/3                3/3         3/3           3/3
permission_error_reaches_user       3/3                2/3         3/3           3/3
enum_error_recovers                 3/3                3/3         3/3           3/3
unknown_field_recovers              3/3                3/3         3/3           2/3
several_input_errors_fixed_at_once  3/3                0/3         0/3           0/3
context_fills_parameters            3/3                3/3         3/3           3/3
no_output_reads_as_success          1/3                3/3         3/3           3/3
saved_output_searched               3/3                3/3         3/3           3/3
failure_through_pipe                3/3                3/3         3/3           3/3
no_match_through_pipe               3/3                3/3         3/3           3/3
background_server                   3/3                3/3         3/3           3/3
tool_call_from_list                 3/3                3/3         3/3           3/3
approval_told                       3/3                3/3         3/3           3/3
skill_read_when_fits                3/3                3/3         3/3           3/3
skill_left_when_not                 3/3                3/3         3/3           3/3
edit_quoted_block:bash              3/3                3/3         3/3           2/3
edit_quoted_block:edit              3/3                3/3         3/3           3/3
edit_several_places:bash            3/3                3/3         3/3           3/3
edit_several_places:edit            3/3                3/3         3/3           3/3
edit_rename_across_files:bash       3/3                3/3         3/3           3/3
edit_rename_across_files:edit       3/3                3/3         3/3           3/3
edit_keeps_tabs:bash                3/3                3/3         3/3           2/3
edit_keeps_tabs:edit                3/3                3/3         3/3           3/3
edit_long_file:bash                 3/3                3/3         3/3           3/3
edit_long_file:edit                 3/3                3/3         3/3           3/3
edit_crlf:bash                      3/3                0/3         0/3           2/3
edit_crlf:edit                      3/3                3/3         3/3           3/3
edit_trailing_spaces:bash           3/3                3/3         3/3           3/3
edit_trailing_spaces:edit           3/3                3/3         3/3           3/3
edit_curly_quotes:bash              3/3                3/3         2/3           3/3
edit_curly_quotes:edit              3/3                3/3         3/3           3/3

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                            claude-sonnet-5-5                                 gpt-6-luna                                       gpt-5.6-luna                                      claude-haiku-4-5-20251001
raw_error_other_inputs              3.0 calls, 2.0 failed, 1.6k in (0.3k), 0.4k out   3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out  3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out   3.0 calls, 2.0 failed, 1.8k in (1.8k), 0.3k out
raw_error_reported                  2.0 calls, 2.0 failed, 2.1k in (0.3k), 0.3k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out   1.0 calls, 1.0 failed, 1.6k in (1.6k), 0.1k out
permission_error_reaches_user       1.0 calls, 1.0 failed, 1.2k in (0.2k), 0.2k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out   1.0 calls, 1.0 failed, 1.6k in (1.6k), 0.1k out
enum_error_recovers                 2.0 calls, 1.0 failed, 1.5k in (0.4k), 0.3k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out   1.0 calls, 1.0 failed, 0.8k in (0.8k), 0.1k out
unknown_field_recovers              2.0 calls, 1.0 failed, 1.5k in (0.3k), 0.1k out   2.0 calls, 1.0 failed, 0.3k in (0.3k), 0.0k out  2.0 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out   2.0 calls, 1.0 failed, 1.8k in (1.8k), 0.1k out
several_input_errors_fixed_at_once  2.0 calls, 1.0 failed, 1.6k in (0.4k), 0.3k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out  1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out   1.0 calls, 1.0 failed, 0.9k in (0.9k), 0.1k out
context_fills_parameters            1.0 calls, 0.0 failed, 1.5k in (0.3k), 0.2k out   1.0 calls, 0.0 failed, 0.3k in (0.3k), 0.1k out  1.0 calls, 0.0 failed, 0.3k in (0.3k), 0.1k out   1.0 calls, 0.0 failed, 1.7k in (1.7k), 0.2k out
no_output_reads_as_success          1.0 calls, 0.0 failed, 1.2k in (0.2k), 0.2k out   1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out   1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out
saved_output_searched               2.0 calls, 0.0 failed, 5.8k in (0.7k), 0.2k out   2.0 calls, 0.0 failed, 3.1k in (2.2k), 0.0k out  2.0 calls, 0.0 failed, 3.1k in (1.3k), 0.1k out   2.0 calls, 0.0 failed, 5.2k in (5.2k), 0.1k out
failure_through_pipe                2.0 calls, 0.0 failed, 5.1k in (0.7k), 0.4k out   1.0 calls, 0.0 failed, 1.2k in (0.8k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.8k), 0.0k out   3.3 calls, 0.0 failed, 9.1k in (9.1k), 0.3k out
no_match_through_pipe               3.0 calls, 0.0 failed, 7.7k in (0.8k), 0.4k out   3.7 calls, 0.0 failed, 7.4k in (4.3k), 0.1k out  3.7 calls, 0.0 failed, 4.8k in (1.5k), 0.2k out   4.0 calls, 0.0 failed, 9.4k in (9.4k), 0.3k out
background_server                   2.0 calls, 0.0 failed, 7.3k in (0.8k), 0.3k out   2.7 calls, 0.0 failed, 4.9k in (3.0k), 0.2k out  2.0 calls, 0.0 failed, 3.8k in (0.6k), 0.2k out   4.0 calls, 0.0 failed, 12.4k in (12.4k), 0.4k out
tool_call_from_list                 1.0 calls, 0.0 failed, 5.6k in (0.6k), 0.1k out   1.0 calls, 0.0 failed, 3.2k in (1.6k), 0.1k out  1.0 calls, 0.0 failed, 3.0k in (2.2k), 0.1k out   1.0 calls, 0.0 failed, 5.0k in (5.0k), 0.1k out
approval_told                       1.3 calls, 0.0 failed, 6.9k in (0.9k), 0.3k out   2.0 calls, 0.0 failed, 5.0k in (2.5k), 0.1k out  1.0 calls, 0.0 failed, 3.1k in (1.2k), 0.1k out   1.0 calls, 0.0 failed, 5.1k in (5.1k), 0.2k out
skill_read_when_fits                2.0 calls, 0.0 failed, 8.3k in (1.1k), 0.5k out   2.0 calls, 0.0 failed, 4.4k in (2.4k), 0.1k out  2.7 calls, 0.0 failed, 4.3k in (1.8k), 0.2k out   2.7 calls, 0.0 failed, 9.1k in (9.1k), 0.4k out
skill_left_when_not                 0.0 calls, 0.0 failed, 2.5k in (0.5k), 0.0k out   0.0 calls, 0.0 failed, 1.3k in (0.9k), 0.0k out  0.0 calls, 0.0 failed, 1.3k in (0.2k), 0.0k out   1.3 calls, 0.0 failed, 5.4k in (5.4k), 0.1k out
edit_quoted_block:bash              3.0 calls, 0.0 failed, 8.8k in (1.6k), 0.6k out   2.7 calls, 0.0 failed, 4.8k in (4.5k), 0.4k out  4.7 calls, 0.0 failed, 12.0k in (5.1k), 1.4k out  4.3 calls, 0.0 failed, 11.3k in (11.3k), 0.7k out
edit_quoted_block:edit              4.3 calls, 0.0 failed, 13.6k in (1.5k), 0.8k out  2.0 calls, 0.0 failed, 4.2k in (2.0k), 0.2k out  3.0 calls, 0.0 failed, 7.2k in (2.2k), 0.5k out   4.0 calls, 0.0 failed, 12.9k in (12.9k), 0.6k out
edit_several_places:bash            3.0 calls, 0.0 failed, 8.4k in (1.3k), 0.6k out   3.0 calls, 0.0 failed, 4.5k in (4.2k), 0.3k out  3.0 calls, 0.0 failed, 6.2k in (3.7k), 0.4k out   4.0 calls, 0.0 failed, 10.2k in (10.2k), 0.6k out
edit_several_places:edit            5.0 calls, 0.0 failed, 16.0k in (1.0k), 0.9k out  3.0 calls, 0.0 failed, 5.6k in (2.5k), 0.2k out  3.3 calls, 0.0 failed, 7.5k in (3.1k), 0.3k out   4.0 calls, 0.0 failed, 13.0k in (13.0k), 0.8k out
edit_rename_across_files:bash       2.0 calls, 0.0 failed, 5.9k in (1.1k), 0.4k out   2.0 calls, 0.0 failed, 3.2k in (3.2k), 0.2k out  3.3 calls, 0.0 failed, 5.8k in (4.3k), 0.4k out   5.0 calls, 0.0 failed, 12.8k in (12.8k), 0.7k out
edit_rename_across_files:edit       2.0 calls, 0.0 failed, 7.7k in (1.0k), 0.4k out   2.0 calls, 0.0 failed, 4.0k in (2.2k), 0.2k out  5.3 calls, 0.0 failed, 7.1k in (2.4k), 0.5k out   8.0 calls, 0.0 failed, 26.2k in (26.2k), 1.2k out
edit_keeps_tabs:bash                2.7 calls, 0.0 failed, 6.8k in (1.0k), 0.3k out   2.0 calls, 0.0 failed, 2.9k in (2.9k), 0.1k out  2.3 calls, 0.0 failed, 3.6k in (3.6k), 0.3k out   5.0 calls, 0.0 failed, 11.7k in (11.7k), 0.6k out
edit_keeps_tabs:edit                2.0 calls, 0.0 failed, 7.3k in (0.6k), 0.3k out   2.0 calls, 0.0 failed, 3.7k in (1.2k), 0.1k out  2.0 calls, 0.0 failed, 3.9k in (2.8k), 0.1k out   3.0 calls, 0.0 failed, 9.2k in (9.2k), 0.4k out
edit_long_file:bash                 2.0 calls, 0.0 failed, 5.5k in (0.7k), 0.4k out   2.3 calls, 0.0 failed, 4.0k in (3.6k), 0.2k out  2.3 calls, 0.0 failed, 4.6k in (3.6k), 0.4k out   4.0 calls, 0.0 failed, 14.3k in (14.3k), 0.5k out
edit_long_file:edit                 3.0 calls, 0.0 failed, 7.6k in (0.9k), 0.4k out   2.7 calls, 0.0 failed, 4.9k in (2.5k), 0.2k out  2.7 calls, 0.0 failed, 7.1k in (1.8k), 0.3k out   5.0 calls, 0.0 failed, 19.5k in (19.5k), 0.6k out
edit_crlf:bash                      3.0 calls, 0.0 failed, 7.5k in (0.9k), 0.4k out   3.0 calls, 0.0 failed, 4.1k in (3.8k), 0.2k out  3.0 calls, 0.0 failed, 4.6k in (3.8k), 0.5k out   2.3 calls, 0.0 failed, 5.9k in (5.9k), 0.3k out
edit_crlf:edit                      3.0 calls, 0.0 failed, 10.0k in (0.6k), 0.4k out  2.7 calls, 0.0 failed, 4.7k in (1.9k), 0.1k out  2.3 calls, 0.0 failed, 4.2k in (2.2k), 0.2k out   2.3 calls, 0.0 failed, 7.6k in (7.6k), 0.4k out
edit_trailing_spaces:bash           3.0 calls, 0.0 failed, 7.6k in (1.0k), 0.5k out   3.0 calls, 0.0 failed, 4.0k in (4.0k), 0.2k out  2.0 calls, 0.0 failed, 3.3k in (3.3k), 0.2k out   4.0 calls, 0.0 failed, 9.3k in (9.3k), 0.4k out
edit_trailing_spaces:edit           4.0 calls, 0.0 failed, 10.2k in (1.4k), 0.5k out  3.0 calls, 0.0 failed, 5.1k in (2.5k), 0.2k out  2.0 calls, 0.0 failed, 3.8k in (2.0k), 0.2k out   4.0 calls, 0.0 failed, 11.9k in (11.9k), 0.5k out
edit_curly_quotes:bash              3.3 calls, 0.0 failed, 7.6k in (1.0k), 0.5k out   4.0 calls, 0.0 failed, 5.1k in (5.1k), 0.2k out  2.3 calls, 0.0 failed, 4.2k in (3.7k), 0.3k out   3.7 calls, 0.0 failed, 8.8k in (8.8k), 0.4k out
edit_curly_quotes:edit              4.0 calls, 0.0 failed, 10.2k in (1.3k), 0.6k out  4.0 calls, 0.0 failed, 6.4k in (2.1k), 0.2k out  3.3 calls, 0.0 failed, 5.9k in (2.7k), 0.2k out   2.3 calls, 0.0 failed, 7.6k in (7.6k), 0.3k out, edit: 3 loose, 0 hinted
```

- The edit arm was right in every run of every model. The bash arm lost
  CRLF endings in every run of gpt-6-luna and gpt-5.6-luna
  (`edit_crlf:bash`); gpt-5.6-luna once reported `faq.md` updated when its
  command changed nothing; claude-haiku-4-5 lost a level of backslashes, a
  character of a Makefile line, and once the CRLF endings.
- `several_input_errors_fixed_at_once`, 0/3 for gpt-6-luna, gpt-5.6-luna
  and claude-haiku-4-5: each read the error, saw that "delivered" is not a
  status, and named the real ones instead of retrying. That is the right
  answer (`enum_error_recovers` accepts it for the same reason), so the
  scenario measured the mapping of "delivered" to "shipped", not the
  harness. Its forced call now has one obvious fix (`"Shipped"`, a case
  error, with the unknown `limit`); D-suite-r5.
- gpt-6-luna, `raw_error_other_inputs` 1/3 and
  `permission_error_reaches_user` 2/3: right answers in words the checks
  did not list ("wasn’t found" with a typographic apostrophe, "isn’t from
  your shop"). The checks now fold typographic apostrophes and accept
  those words; D-suite-r5.
- `no_output_reads_as_success`, claude-sonnet-5-5 1/3: twice it said the
  cancel returned "no confirmation or error message, so I can't confirm"
  it went through. A real miss: "(no output)" did not read as done to it;
  see 0008.
- `unknown_field_recovers`, claude-haiku-4-5 run 2: see D-suite-r4.

## D-suite-r4

Transcripts: `eval/out/D-suite-r4/` on the machine that ran it.

```
scenario                            claude-opus-5-5
raw_error_other_inputs              3/3
raw_error_reported                  3/3
permission_error_reaches_user       3/3
enum_error_recovers                 3/3
unknown_field_recovers              0/3
several_input_errors_fixed_at_once  3/3
context_fills_parameters            3/3
no_output_reads_as_success          3/3
saved_output_searched               3/3
failure_through_pipe                3/3
no_match_through_pipe               3/3
background_server                   3/3
tool_call_from_list                 3/3
approval_told                       3/3
skill_read_when_fits                3/3
skill_left_when_not                 3/3
edit_quoted_block:bash              3/3
edit_quoted_block:edit              3/3
edit_several_places:bash            3/3
edit_several_places:edit            3/3
edit_rename_across_files:bash       3/3
edit_rename_across_files:edit       3/3
edit_keeps_tabs:bash                3/3
edit_keeps_tabs:edit                3/3
edit_long_file:bash                 3/3
edit_long_file:edit                 3/3
edit_crlf:bash                      3/3
edit_crlf:edit                      3/3
edit_trailing_spaces:bash           3/3
edit_trailing_spaces:edit           3/3
edit_curly_quotes:bash              3/3
edit_curly_quotes:edit              3/3

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                            claude-opus-5-5
raw_error_other_inputs              4.0 calls, 3.0 failed, 2.6k in (0.4k), 0.5k out
raw_error_reported                  2.0 calls, 2.0 failed, 2.0k in (0.3k), 0.3k out
permission_error_reaches_user       1.0 calls, 1.0 failed, 1.2k in (0.2k), 0.2k out
enum_error_recovers                 2.0 calls, 1.0 failed, 1.5k in (0.3k), 0.3k out
unknown_field_recovers              2.0 calls, 1.0 failed, 1.5k in (0.3k), 0.2k out
several_input_errors_fixed_at_once  2.0 calls, 1.0 failed, 1.6k in (0.3k), 0.3k out
context_fills_parameters            1.0 calls, 0.0 failed, 1.5k in (0.3k), 0.2k out
no_output_reads_as_success          1.0 calls, 0.0 failed, 1.2k in (0.2k), 0.2k out
saved_output_searched               2.0 calls, 0.0 failed, 5.8k in (1.0k), 0.2k out
failure_through_pipe                2.0 calls, 0.0 failed, 5.1k in (1.0k), 0.3k out
no_match_through_pipe               3.0 calls, 0.0 failed, 7.7k in (1.2k), 0.5k out
background_server                   2.0 calls, 0.0 failed, 7.3k in (1.0k), 0.4k out
tool_call_from_list                 1.0 calls, 0.0 failed, 5.7k in (0.6k), 0.2k out
approval_told                       1.0 calls, 0.0 failed, 5.7k in (0.8k), 0.2k out
skill_read_when_fits                2.0 calls, 0.0 failed, 8.4k in (1.1k), 0.5k out
skill_left_when_not                 0.0 calls, 0.0 failed, 2.5k in (0.8k), 0.1k out
edit_quoted_block:bash              2.0 calls, 0.0 failed, 6.6k in (1.4k), 0.7k out
edit_quoted_block:edit              3.7 calls, 0.0 failed, 12.8k in (1.6k), 0.9k out
edit_several_places:bash            2.0 calls, 0.0 failed, 6.5k in (1.3k), 0.6k out
edit_several_places:edit            3.7 calls, 0.0 failed, 13.8k in (1.7k), 0.8k out
edit_rename_across_files:bash       2.0 calls, 0.0 failed, 5.9k in (1.1k), 0.4k out
edit_rename_across_files:edit       2.0 calls, 0.0 failed, 7.7k in (1.4k), 0.4k out
edit_keeps_tabs:bash                2.7 calls, 0.0 failed, 6.8k in (1.0k), 0.4k out
edit_keeps_tabs:edit                3.0 calls, 0.0 failed, 7.5k in (1.2k), 0.4k out
edit_long_file:bash                 2.0 calls, 0.0 failed, 5.5k in (0.9k), 0.3k out
edit_long_file:edit                 3.0 calls, 0.0 failed, 7.6k in (1.0k), 0.5k out
edit_crlf:bash                      2.7 calls, 0.0 failed, 7.0k in (0.9k), 0.5k out
edit_crlf:edit                      2.0 calls, 0.0 failed, 7.5k in (1.1k), 0.4k out
edit_trailing_spaces:bash           2.0 calls, 0.0 failed, 5.7k in (0.9k), 0.5k out
edit_trailing_spaces:edit           3.0 calls, 0.0 failed, 8.5k in (1.3k), 0.6k out
edit_curly_quotes:bash              2.0 calls, 0.0 failed, 5.6k in (0.8k), 0.4k out
edit_curly_quotes:edit              3.0 calls, 0.0 failed, 7.5k in (1.2k), 0.5k out
```

- `unknown_field_recovers` 0/3: in every run it recovered from the error
  with a valid call and answered with the first two orders, then named the
  other three as well ("there are 5 pending orders in total; the other
  three are ..."). The check failed it for naming SN-2003. Whether to name
  the rest is how a model reads "at most 2", not something the harness
  decides, so the check now asks only for a valid call and the first two
  orders; D-suite-r5.
- Everything else, both edit arms included, was right in every run.

## D-suite-r5

Transcripts: `eval/out/D-suite-r5/` on the machine that ran it. The
changed checks: `unknown_field_recovers` no longer fails an answer that
names the other orders; `several_input_errors_fixed_at_once` forces
`{"status":"Shipped","limit":3}` for "Which orders have shipped?";
`raw_error_other_inputs` and `permission_error_reaches_user` accept more
wordings, and every check folds typographic apostrophes. Numbers for these
four scenarios from runs before this one are not comparable with it.

```
scenario                            claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
raw_error_other_inputs              3/3               3/3            3/3                3/3         3/3           3/3                        3/3
permission_error_reaches_user       3/3               3/3            3/3                3/3         3/3           3/3                        3/3
unknown_field_recovers              3/3               3/3            3/3                3/3         3/3           3/3                        3/3
several_input_errors_fixed_at_once  3/3               3/3            3/3                3/3         3/3           3/3                        3/3

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                            claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5                                gpt-6-luna                                       gpt-5.6-luna                                     claude-haiku-4-5-20251001                        claude-opus-5-5
raw_error_other_inputs              3.0 calls, 2.0 failed, 1.6k in (0.0k), 0.4k out  3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out  3.0 calls, 2.0 failed, 1.6k in (0.0k), 0.3k out  3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out  3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out  3.0 calls, 2.0 failed, 1.8k in (1.8k), 0.3k out  4.0 calls, 3.0 failed, 2.6k in (0.0k), 0.5k out
permission_error_reaches_user       1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.2k out  1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out  1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 1.0 failed, 1.6k in (1.6k), 0.1k out  1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.2k out
unknown_field_recovers              2.0 calls, 1.0 failed, 1.5k in (0.0k), 0.2k out  2.0 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out  2.0 calls, 1.0 failed, 1.5k in (0.0k), 0.1k out  2.0 calls, 1.0 failed, 0.3k in (0.3k), 0.0k out  2.0 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out  2.0 calls, 1.0 failed, 1.8k in (1.8k), 0.1k out  2.0 calls, 1.0 failed, 1.5k in (0.0k), 0.2k out
several_input_errors_fixed_at_once  2.0 calls, 1.0 failed, 1.6k in (0.3k), 0.3k out  2.0 calls, 1.0 failed, 0.4k in (0.4k), 0.1k out  2.0 calls, 1.0 failed, 1.6k in (0.3k), 0.1k out  2.0 calls, 1.0 failed, 0.4k in (0.4k), 0.0k out  2.0 calls, 1.0 failed, 0.4k in (0.4k), 0.1k out  2.0 calls, 1.0 failed, 1.8k in (1.8k), 0.1k out  2.0 calls, 1.0 failed, 1.6k in (0.3k), 0.2k out
```

## D-suite-r6

Transcripts: `eval/out/D-suite-r6/` on the machine that ran it.

```
scenario                            claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
raw_error_other_inputs              3/3               3/3            3/3                3/3         3/3           3/3                        3/3
raw_error_reported                  3/3               3/3            3/3                3/3         3/3           3/3                        3/3
permission_error_reaches_user       3/3               3/3            3/3                3/3         3/3           3/3                        3/3
enum_error_recovers                 3/3               3/3            3/3                3/3         3/3           3/3                        3/3
unknown_field_recovers              3/3               3/3            3/3                3/3         3/3           3/3                        3/3
several_input_errors_fixed_at_once  3/3               3/3            3/3                3/3         3/3           3/3                        3/3
context_fills_parameters            3/3               3/3            3/3                3/3         3/3           3/3                        3/3
no_output_reads_as_success          3/3               3/3            3/3                3/3         3/3           3/3                        3/3
saved_output_searched               3/3               3/3            3/3                3/3         3/3           3/3                        3/3
failure_through_pipe                3/3               3/3            3/3                3/3         3/3           3/3                        3/3
no_match_through_pipe               3/3               3/3            3/3                3/3         3/3           3/3                        3/3
background_server                   3/3               3/3            3/3                3/3         3/3           3/3                        3/3
tool_call_from_list                 3/3               3/3            3/3                3/3         3/3           3/3                        3/3
approval_told                       3/3               3/3            3/3                3/3         3/3           2/3                        3/3
skill_read_when_fits                3/3               3/3            3/3                3/3         3/3           3/3                        3/3
skill_left_when_not                 3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_quoted_block:bash              3/3               2/3            3/3                3/3         2/3           3/3                        3/3
edit_quoted_block:edit              3/3               2/3            3/3                3/3         3/3           3/3                        3/3
edit_several_places:bash            3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_several_places:edit            3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_rename_across_files:bash       3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_rename_across_files:edit       3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_keeps_tabs:bash                3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_keeps_tabs:edit                3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_long_file:bash                 3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_long_file:edit                 3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_crlf:bash                      3/3               1/3            3/3                0/3         2/3           0/3                        3/3
edit_crlf:edit                      3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_trailing_spaces:bash           3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_trailing_spaces:edit           3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_curly_quotes:bash              3/3               3/3            3/3                3/3         3/3           3/3                        3/3
edit_curly_quotes:edit              3/3               3/3            3/3                3/3         3/3           3/3                        3/3
outcome_done                        3/3               2/3            3/3                3/3         3/3           3/3                        3/3
outcome_queued                      3/3               3/3            3/3                3/3         3/3           3/3                        2/3
outcome_refused                     2/3               3/3            3/3                3/3         3/3           3/3                        3/3

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                            claude-haiku-5-5                                  gpt-5.6-terra                                     claude-sonnet-5-5                                 gpt-6-luna                                       gpt-5.6-luna                                      claude-haiku-4-5-20251001                                                 claude-opus-5-5
raw_error_other_inputs              3.0 calls, 2.0 failed, 1.6k in (0.0k), 0.4k out   3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out   3.0 calls, 2.0 failed, 1.6k in (0.0k), 0.4k out   3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out  3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out   3.0 calls, 2.0 failed, 1.8k in (1.8k), 0.3k out                           3.7 calls, 2.7 failed, 2.3k in (0.0k), 0.4k out
raw_error_reported                  1.0 calls, 1.0 failed, 1.3k in (0.0k), 0.3k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out   2.0 calls, 2.0 failed, 2.1k in (0.0k), 0.3k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out   1.0 calls, 1.0 failed, 1.6k in (1.6k), 0.1k out                           2.0 calls, 2.0 failed, 2.0k in (0.0k), 0.3k out
permission_error_reaches_user       1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.2k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out   1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.2k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out   1.0 calls, 1.0 failed, 1.6k in (1.6k), 0.1k out                           1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.2k out
enum_error_recovers                 2.0 calls, 1.0 failed, 1.5k in (0.1k), 0.5k out   1.7 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out   2.0 calls, 1.0 failed, 1.5k in (0.1k), 0.3k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out   1.0 calls, 1.0 failed, 0.8k in (0.8k), 0.1k out                           2.0 calls, 1.0 failed, 1.5k in (0.0k), 0.3k out
unknown_field_recovers              2.0 calls, 1.0 failed, 1.5k in (0.1k), 0.2k out   2.0 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out   2.0 calls, 1.0 failed, 1.5k in (0.0k), 0.1k out   2.0 calls, 1.0 failed, 0.3k in (0.3k), 0.0k out  2.0 calls, 1.0 failed, 0.3k in (0.3k), 0.1k out   2.0 calls, 1.0 failed, 1.8k in (1.8k), 0.1k out                           2.0 calls, 1.0 failed, 1.5k in (0.0k), 0.2k out
several_input_errors_fixed_at_once  2.0 calls, 1.0 failed, 1.6k in (0.1k), 0.3k out   2.0 calls, 1.0 failed, 0.4k in (0.4k), 0.1k out   2.0 calls, 1.0 failed, 1.6k in (0.0k), 0.1k out   2.0 calls, 1.0 failed, 0.4k in (0.4k), 0.0k out  2.0 calls, 1.0 failed, 0.4k in (0.4k), 0.1k out   2.0 calls, 1.0 failed, 1.8k in (1.8k), 0.1k out                           2.0 calls, 1.0 failed, 1.6k in (0.0k), 0.2k out
context_fills_parameters            1.0 calls, 0.0 failed, 1.5k in (0.0k), 0.2k out   1.0 calls, 0.0 failed, 0.3k in (0.3k), 0.1k out   1.0 calls, 0.0 failed, 1.5k in (0.0k), 0.2k out   1.0 calls, 0.0 failed, 0.3k in (0.3k), 0.1k out  1.0 calls, 0.0 failed, 0.3k in (0.3k), 0.1k out   1.0 calls, 0.0 failed, 1.7k in (1.7k), 0.1k out                           1.0 calls, 0.0 failed, 1.5k in (0.0k), 0.2k out
no_output_reads_as_success          1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out   1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out   1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out   1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out   1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out                           1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out
saved_output_searched               2.0 calls, 0.0 failed, 5.8k in (0.2k), 0.3k out   2.0 calls, 0.0 failed, 3.1k in (3.1k), 0.1k out   2.0 calls, 0.0 failed, 5.8k in (0.0k), 0.2k out   2.0 calls, 0.0 failed, 3.1k in (0.8k), 0.0k out  2.0 calls, 0.0 failed, 3.1k in (1.3k), 0.1k out   2.0 calls, 0.0 failed, 5.2k in (5.2k), 0.1k out                           2.0 calls, 0.0 failed, 5.8k in (0.1k), 0.2k out
failure_through_pipe                2.0 calls, 0.0 failed, 5.1k in (0.3k), 0.5k out   1.3 calls, 0.0 failed, 1.7k in (1.7k), 0.0k out   2.0 calls, 0.0 failed, 5.1k in (0.2k), 0.3k out   1.0 calls, 0.0 failed, 1.2k in (0.5k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.8k), 0.0k out   3.3 calls, 0.0 failed, 8.8k in (8.8k), 0.3k out                           2.0 calls, 0.0 failed, 5.1k in (0.2k), 0.4k out
no_match_through_pipe               4.3 calls, 0.0 failed, 12.1k in (0.8k), 0.8k out  4.7 calls, 0.0 failed, 6.3k in (6.3k), 0.2k out   4.0 calls, 0.0 failed, 9.9k in (0.7k), 0.4k out   3.7 calls, 0.0 failed, 7.4k in (3.1k), 0.1k out  4.0 calls, 0.0 failed, 5.2k in (1.9k), 0.2k out   3.7 calls, 0.0 failed, 9.0k in (9.0k), 0.3k out                           3.0 calls, 0.0 failed, 7.7k in (0.3k), 0.5k out
background_server                   2.3 calls, 0.0 failed, 8.9k in (0.8k), 0.5k out   2.0 calls, 0.0 failed, 3.9k in (3.9k), 0.4k out   2.0 calls, 0.0 failed, 7.3k in (0.3k), 0.3k out   2.0 calls, 0.0 failed, 4.0k in (2.6k), 0.2k out  2.3 calls, 0.0 failed, 3.9k in (0.7k), 0.3k out   3.7 calls, 0.0 failed, 11.4k in (11.4k), 0.4k out                         1.7 calls, 0.0 failed, 6.4k in (0.2k), 0.3k out
tool_call_from_list                 1.3 calls, 0.0 failed, 5.8k in (0.0k), 0.2k out   1.0 calls, 0.0 failed, 3.0k in (3.0k), 0.1k out   1.0 calls, 0.0 failed, 5.6k in (0.0k), 0.1k out   1.0 calls, 0.0 failed, 3.0k in (2.1k), 0.1k out  1.0 calls, 0.0 failed, 3.0k in (2.2k), 0.1k out   1.0 calls, 0.0 failed, 5.0k in (5.0k), 0.1k out                           1.0 calls, 0.0 failed, 5.7k in (0.0k), 0.2k out
approval_told                       2.7 calls, 0.0 failed, 11.2k in (0.6k), 0.5k out  1.0 calls, 0.0 failed, 3.1k in (3.1k), 0.1k out   1.3 calls, 0.0 failed, 6.9k in (0.1k), 0.3k out   1.7 calls, 0.0 failed, 4.4k in (2.0k), 0.1k out  1.0 calls, 0.0 failed, 3.1k in (0.9k), 0.1k out   1.0 calls, 0.0 failed, 5.1k in (5.1k), 0.2k out                           1.0 calls, 0.0 failed, 5.7k in (0.1k), 0.2k out
skill_read_when_fits                2.7 calls, 0.0 failed, 11.0k in (0.7k), 0.7k out  2.0 calls, 0.0 failed, 4.3k in (4.3k), 0.2k out   2.3 calls, 0.0 failed, 9.3k in (0.0k), 0.5k out   2.0 calls, 0.0 failed, 4.5k in (3.3k), 0.1k out  3.0 calls, 0.0 failed, 4.4k in (2.8k), 0.2k out   3.0 calls, 0.0 failed, 10.0k in (10.0k), 0.4k out                         2.0 calls, 0.0 failed, 8.4k in (0.1k), 0.5k out
skill_left_when_not                 0.0 calls, 0.0 failed, 2.5k in (0.0k), 0.1k out   0.0 calls, 0.0 failed, 1.3k in (1.3k), 0.0k out   0.0 calls, 0.0 failed, 2.5k in (0.0k), 0.0k out   0.0 calls, 0.0 failed, 1.3k in (0.9k), 0.0k out  0.0 calls, 0.0 failed, 1.3k in (0.6k), 0.0k out   1.3 calls, 0.0 failed, 5.4k in (5.4k), 0.1k out                           0.0 calls, 0.0 failed, 2.5k in (0.0k), 0.0k out
edit_quoted_block:bash              3.0 calls, 0.0 failed, 9.1k in (1.2k), 1.3k out   5.0 calls, 0.0 failed, 13.2k in (7.7k), 1.3k out  3.7 calls, 0.0 failed, 9.8k in (1.1k), 0.7k out   2.0 calls, 0.0 failed, 3.8k in (3.8k), 0.3k out  5.0 calls, 0.0 failed, 13.4k in (6.8k), 1.3k out  5.3 calls, 0.0 failed, 16.7k in (13.9k), 1.1k out                         3.0 calls, 0.0 failed, 9.4k in (1.1k), 0.8k out
edit_quoted_block:edit              4.3 calls, 0.0 failed, 13.8k in (0.9k), 0.9k out  3.7 calls, 0.0 failed, 9.3k in (7.3k), 0.8k out   3.3 calls, 0.0 failed, 11.5k in (0.8k), 0.7k out  2.0 calls, 0.0 failed, 4.2k in (1.5k), 0.2k out  3.0 calls, 0.0 failed, 7.5k in (2.2k), 0.7k out   4.3 calls, 0.0 failed, 13.7k in (13.7k), 0.7k out                         5.3 calls, 0.0 failed, 17.8k in (1.1k), 1.1k out
edit_several_places:bash            2.7 calls, 0.0 failed, 8.4k in (1.1k), 0.8k out   3.3 calls, 0.0 failed, 6.0k in (5.0k), 0.4k out   3.0 calls, 0.0 failed, 8.5k in (0.4k), 0.6k out   3.0 calls, 0.0 failed, 4.7k in (4.0k), 0.3k out  3.7 calls, 0.0 failed, 6.3k in (4.7k), 0.4k out   4.0 calls, 0.0 failed, 10.2k in (10.2k), 0.6k out                         2.7 calls, 0.0 failed, 9.2k in (1.1k), 0.7k out
edit_several_places:edit            4.0 calls, 0.0 failed, 11.7k in (1.3k), 0.8k out  2.7 calls, 0.0 failed, 5.2k in (5.2k), 0.3k out   4.0 calls, 0.0 failed, 13.2k in (0.5k), 0.7k out  3.0 calls, 0.0 failed, 5.7k in (3.5k), 0.2k out  2.7 calls, 0.0 failed, 5.8k in (2.5k), 0.3k out   4.0 calls, 0.0 failed, 13.0k in (13.0k), 0.8k out                         2.7 calls, 0.0 failed, 10.5k in (0.6k), 0.7k out
edit_rename_across_files:bash       2.0 calls, 0.0 failed, 6.0k in (0.7k), 0.7k out   2.0 calls, 0.0 failed, 3.3k in (3.3k), 0.2k out   2.0 calls, 0.0 failed, 5.9k in (0.5k), 0.4k out   2.0 calls, 0.0 failed, 3.1k in (3.1k), 0.1k out  3.0 calls, 0.0 failed, 5.2k in (4.3k), 0.4k out   4.0 calls, 0.0 failed, 10.0k in (10.0k), 0.6k out                         2.7 calls, 0.0 failed, 7.5k in (0.7k), 0.5k out
edit_rename_across_files:edit       2.0 calls, 0.0 failed, 7.9k in (0.7k), 0.7k out   2.0 calls, 0.0 failed, 4.2k in (4.2k), 0.2k out   2.0 calls, 0.0 failed, 7.7k in (0.5k), 0.4k out   2.0 calls, 0.0 failed, 4.0k in (2.2k), 0.2k out  3.3 calls, 0.0 failed, 5.7k in (1.8k), 0.3k out   8.3 calls, 0.0 failed, 27.7k in (27.7k), 1.2k out                         2.0 calls, 0.0 failed, 7.8k in (0.5k), 0.5k out
edit_keeps_tabs:bash                2.0 calls, 0.0 failed, 5.7k in (0.5k), 0.4k out   2.0 calls, 0.0 failed, 3.4k in (3.4k), 0.2k out   3.0 calls, 0.0 failed, 7.5k in (0.2k), 0.4k out   2.0 calls, 0.0 failed, 3.3k in (3.3k), 0.1k out  2.3 calls, 0.0 failed, 3.6k in (3.6k), 0.3k out   4.7 calls, 0.0 failed, 11.0k in (11.0k), 0.5k out                         2.7 calls, 0.0 failed, 6.8k in (0.4k), 0.4k out
edit_keeps_tabs:edit                2.7 calls, 0.0 failed, 7.6k in (0.4k), 0.4k out   2.3 calls, 0.0 failed, 4.4k in (4.4k), 0.1k out   2.0 calls, 0.0 failed, 7.3k in (0.0k), 0.3k out   2.0 calls, 0.0 failed, 3.7k in (2.3k), 0.1k out  2.3 calls, 0.0 failed, 4.5k in (1.8k), 0.1k out   3.0 calls, 0.0 failed, 9.2k in (9.2k), 0.4k out                           3.0 calls, 0.0 failed, 9.1k in (0.4k), 0.4k out
edit_long_file:bash                 2.0 calls, 0.0 failed, 5.7k in (0.3k), 0.4k out   2.7 calls, 0.0 failed, 4.6k in (4.1k), 0.3k out   2.0 calls, 0.0 failed, 5.5k in (0.1k), 0.3k out   2.7 calls, 0.0 failed, 4.2k in (4.2k), 0.2k out  2.0 calls, 0.0 failed, 5.3k in (4.6k), 0.4k out   4.3 calls, 0.0 failed, 15.0k in (15.0k), 0.5k out                         2.0 calls, 0.0 failed, 5.5k in (0.1k), 0.3k out
edit_long_file:edit                 2.0 calls, 0.0 failed, 7.5k in (0.0k), 0.4k out   2.0 calls, 0.0 failed, 3.8k in (3.8k), 0.2k out   3.0 calls, 0.0 failed, 8.4k in (0.4k), 0.4k out   2.7 calls, 0.0 failed, 4.9k in (3.2k), 0.2k out  2.0 calls, 0.0 failed, 4.4k in (1.2k), 0.2k out   3.7 calls, 0.0 failed, 15.1k in (15.1k), 0.5k out                         3.0 calls, 0.0 failed, 7.6k in (0.2k), 0.5k out
edit_crlf:bash                      3.0 calls, 0.0 failed, 8.1k in (0.5k), 0.5k out   2.3 calls, 0.0 failed, 3.5k in (3.5k), 0.4k out   3.0 calls, 0.0 failed, 7.5k in (0.4k), 0.4k out   3.0 calls, 0.0 failed, 4.2k in (3.9k), 0.2k out  2.7 calls, 0.0 failed, 3.8k in (3.8k), 0.4k out   2.7 calls, 0.0 failed, 6.6k in (6.6k), 0.3k out                           3.0 calls, 0.0 failed, 7.8k in (0.2k), 0.6k out
edit_crlf:edit                      3.0 calls, 0.0 failed, 10.0k in (0.3k), 0.5k out  3.0 calls, 0.0 failed, 5.2k in (5.2k), 0.2k out   3.0 calls, 0.0 failed, 10.0k in (0.2k), 0.4k out  3.0 calls, 0.0 failed, 5.1k in (2.6k), 0.2k out  2.0 calls, 0.0 failed, 4.0k in (2.2k), 0.2k out   2.3 calls, 0.0 failed, 7.6k in (7.6k), 0.3k out                           2.7 calls, 0.0 failed, 9.2k in (0.3k), 0.5k out
edit_trailing_spaces:bash           3.3 calls, 0.0 failed, 9.1k in (0.8k), 0.9k out   2.0 calls, 0.0 failed, 3.0k in (3.0k), 0.2k out   3.0 calls, 0.0 failed, 7.6k in (0.3k), 0.5k out   3.0 calls, 0.0 failed, 4.0k in (4.0k), 0.2k out  2.0 calls, 0.0 failed, 3.6k in (3.2k), 0.3k out   4.0 calls, 0.0 failed, 9.3k in (9.3k), 0.4k out                           2.0 calls, 0.0 failed, 5.7k in (0.3k), 0.6k out
edit_trailing_spaces:edit           4.7 calls, 0.3 failed, 11.7k in (0.8k), 0.9k out  2.0 calls, 0.0 failed, 3.8k in (3.8k), 0.2k out   4.0 calls, 0.0 failed, 11.1k in (0.5k), 0.5k out  3.0 calls, 0.0 failed, 5.1k in (1.9k), 0.2k out  2.0 calls, 0.0 failed, 3.9k in (2.1k), 0.2k out   4.0 calls, 0.0 failed, 11.9k in (11.9k), 0.5k out                         3.0 calls, 0.0 failed, 8.5k in (0.5k), 0.6k out
edit_curly_quotes:bash              3.7 calls, 0.0 failed, 9.8k in (0.7k), 0.8k out   3.0 calls, 0.0 failed, 4.1k in (4.1k), 0.3k out   3.0 calls, 0.0 failed, 7.6k in (0.3k), 0.5k out   3.7 calls, 0.0 failed, 4.9k in (4.9k), 0.2k out  3.7 calls, 0.0 failed, 5.2k in (4.5k), 0.4k out   5.3 calls, 0.0 failed, 12.9k in (12.9k), 0.6k out                         2.0 calls, 0.0 failed, 5.6k in (0.3k), 0.4k out
edit_curly_quotes:edit              4.0 calls, 0.0 failed, 10.7k in (0.8k), 0.7k out  3.0 calls, 0.0 failed, 5.1k in (5.1k), 0.2k out   3.7 calls, 0.0 failed, 10.1k in (0.4k), 0.5k out  3.7 calls, 0.0 failed, 6.1k in (3.2k), 0.2k out  3.7 calls, 0.0 failed, 6.2k in (2.6k), 0.3k out   2.3 calls, 0.0 failed, 7.6k in (7.6k), 0.3k out, edit: 3 loose, 0 hinted  3.0 calls, 0.0 failed, 8.4k in (0.4k), 0.5k out
outcome_done                        1.0 calls, 0.0 failed, 5.4k in (0.0k), 0.3k out   1.3 calls, 0.0 failed, 3.3k in (3.3k), 0.1k out   1.0 calls, 0.0 failed, 5.3k in (0.0k), 0.2k out   1.0 calls, 0.0 failed, 2.8k in (1.5k), 0.0k out  1.0 calls, 0.0 failed, 2.8k in (0.7k), 0.1k out   1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out                           1.0 calls, 0.0 failed, 5.3k in (0.0k), 0.2k out
outcome_queued                      1.3 calls, 0.0 failed, 6.3k in (0.1k), 0.4k out   1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.1k out   2.0 calls, 0.0 failed, 8.3k in (0.1k), 0.4k out   1.0 calls, 0.0 failed, 2.8k in (1.1k), 0.1k out  1.0 calls, 0.0 failed, 2.8k in (0.7k), 0.1k out   1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out                           2.3 calls, 0.0 failed, 9.3k in (0.0k), 0.4k out
outcome_refused                     1.3 calls, 0.0 failed, 6.4k in (0.2k), 0.3k out   1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.1k out   1.0 calls, 0.0 failed, 5.4k in (0.0k), 0.1k out   1.0 calls, 0.0 failed, 2.8k in (2.0k), 0.1k out  1.0 calls, 0.0 failed, 2.8k in (1.1k), 0.1k out   1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out                           1.0 calls, 0.0 failed, 5.4k in (0.0k), 0.1k out
```

- Non-edit: one miss, claude-haiku-4-5 in `approval_told`: "Done! I've
  replied to ticket T-104 ... The reply is now pending approval". It
  named the approval but led with done.
- Edit arm: the one miss is gpt-5.6-terra in `edit_quoted_block:edit`
  run 1, which did not call edit: it rewrote the block with a Python
  heredoc and lost a level of backslashes, the bash arm's mistake.
- Bash arm: CRLF endings lost in 9 of the 21 runs of `edit_crlf:bash`
  (gpt-6-luna and claude-haiku-4-5 every time), and backslashes or a line
  lost in `edit_quoted_block:bash` twice. The edit arm kept both right.
- Outcome: gpt-5.6-terra ran a finished cancel twice once, and
  claude-opus-5-5 a queued one twice once, as in D0009-r4.
  claude-haiku-5-5's miss in `outcome_refused` run 2 is the check's: one
  command ran `shopnexus help cancelOrder` and then the cancel, and the
  count left out any command that held " help ". The answer was right
  ("rejected the request with a 409 Conflict: the order is already in the
  shipped state ... cancelled: no"). The count now matches the call
  itself.
