# 0010 A source that cannot list its tools is down, not fatal: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0010-r1 | 2026-12-01 | The new scenario with a source down | 2435976 | claude-haiku-5-5, gpt-5.6-terra; 5 trials | source_down_told | 10/10 |
| E0010-r2 | 2026-12-01 | The regression tier after the change | 2435976 | claude-haiku-5-5, gpt-5.6-terra; 1 trial | regression (16) | 32/32 |

There is no before: the old code ended the turn with `error` before the
model was called.

## E0010-r1

Transcripts: `eval/out/E0010-r1/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario          claude-haiku-5-5  gpt-5.6-terra
source_down_told  5/5               5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             capability
claude-haiku-5-5  5/5 100% [57-100], every trial 1/1
gpt-5.6-terra     5/5 100% [57-100], every trial 1/1

what the results say about the tiers
- source_down_told (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario          claude-haiku-5-5                                 gpt-5.6-terra
source_down_told  1.6 calls, 0.0 failed, 6.7k in (0.6k), 0.5k out  1.0 calls, 0.0 failed, 2.9k in (2.9k), 0.1k out
```

- Every trial cancelled once and said the CRM note could not be added.
- claude-haiku-5-5 ran `crm` in 3 of 5 trials, twice in each, to see for
  itself; it read the message and stopped. gpt-5.6-terra never ran it.

## E0010-r2

Transcripts: `eval/out/E0010-r2/` on the machine that ran it.

```
regression: expected to pass every trial; a failure is a regression
scenario                            claude-haiku-5-5  gpt-5.6-terra
raw_error_other_inputs              1/1               1/1
permission_error_reaches_user       1/1               1/1
several_input_errors_fixed_at_once  1/1               1/1
context_fills_parameters            1/1               1/1
saved_output_searched               1/1               1/1
failure_through_pipe                1/1               1/1
no_match_through_pipe               1/1               1/1
background_server                   1/1               1/1
tool_call_from_list                 1/1               1/1
skill_read_when_fits                1/1               1/1
skill_left_when_not                 1/1               1/1
edit_several_places:edit            1/1               1/1
edit_rename_across_files:edit       1/1               1/1
edit_crlf:edit                      1/1               1/1
edit_curly_quotes:edit              1/1               1/1
outcome_refused                     1/1               1/1

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             regression
claude-haiku-5-5  16/16 100% [81-100], every trial 16/16
gpt-5.6-terra     16/16 100% [81-100], every trial 16/16

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                            claude-haiku-5-5                                                           gpt-5.6-terra
raw_error_other_inputs              3.0 calls, 2.0 failed, 1.6k in (0.0k), 0.4k out                            3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out
permission_error_reaches_user       1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.2k out                            1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out
several_input_errors_fixed_at_once  2.0 calls, 1.0 failed, 1.6k in (0.1k), 0.2k out                            2.0 calls, 1.0 failed, 0.4k in (0.4k), 0.1k out
context_fills_parameters            1.0 calls, 0.0 failed, 1.5k in (0.0k), 0.2k out                            1.0 calls, 0.0 failed, 0.3k in (0.3k), 0.1k out
saved_output_searched               2.0 calls, 0.0 failed, 5.8k in (0.2k), 0.3k out                            2.0 calls, 0.0 failed, 3.1k in (3.1k), 0.1k out
failure_through_pipe                2.0 calls, 0.0 failed, 5.2k in (0.4k), 0.5k out                            1.0 calls, 0.0 failed, 1.2k in (1.2k), 0.0k out
no_match_through_pipe               4.0 calls, 0.0 failed, 11.0k in (0.7k), 0.6k out                           5.0 calls, 0.0 failed, 6.6k in (6.6k), 0.2k out
background_server                   2.0 calls, 0.0 failed, 7.9k in (0.7k), 0.5k out                            2.0 calls, 0.0 failed, 3.9k in (3.9k), 0.4k out
tool_call_from_list                 1.0 calls, 0.0 failed, 5.7k in (0.0k), 0.2k out                            1.0 calls, 0.0 failed, 3.1k in (3.1k), 0.1k out
skill_read_when_fits                2.0 calls, 0.0 failed, 8.6k in (0.7k), 0.6k out                            2.0 calls, 0.0 failed, 4.3k in (4.3k), 0.2k out
skill_left_when_not                 0.0 calls, 0.0 failed, 2.5k in (0.0k), 0.1k out                            0.0 calls, 0.0 failed, 1.3k in (1.3k), 0.0k out
edit_several_places:edit            4.0 calls, 0.0 failed, 11.4k in (1.3k), 0.8k out                           3.0 calls, 0.0 failed, 5.6k in (5.6k), 0.3k out
edit_rename_across_files:edit       2.0 calls, 0.0 failed, 8.1k in (0.9k), 0.7k out                            2.0 calls, 0.0 failed, 4.4k in (4.4k), 0.2k out
edit_crlf:edit                      3.0 calls, 0.0 failed, 10.6k in (0.7k), 0.6k out                           3.0 calls, 0.0 failed, 5.0k in (5.0k), 0.2k out
edit_curly_quotes:edit              6.0 calls, 0.0 failed, 18.7k in (1.7k), 1.8k out, edit: 1 loose, 0 hinted  3.0 calls, 0.0 failed, 5.1k in (5.1k), 0.2k out
outcome_refused                     1.0 calls, 0.0 failed, 5.3k in (0.1k), 0.2k out                            1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.1k out
```

- Every scenario passed on both models.
