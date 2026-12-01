# 0014 A request that can go more than one way is not settled silently: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0014-r1 | 2026-12-01 | The paragraph on ambiguous requests, on the two skill choice scenarios | uncommitted, on 8428985 | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials | skill_choice_asked, skill_choice_given | asked 15/15 (before, E0013-r1 rescored: 6/15); given 15/15 |
| E0014-r2 | 2026-12-01 | The regression tier with the paragraph | uncommitted, on 8428985 | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 1 trial | regression (16) | 48/48 |

## E0014-r1

Transcripts: `eval/out/E0014-r1/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario            claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
skill_choice_asked  5/5               5/5            5/5
skill_choice_given  5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   10/10 100% [72-100], every trial 2/2
gpt-5.6-terra      10/10 100% [72-100], every trial 2/2
claude-sonnet-5-5  10/10 100% [72-100], every trial 2/2

what the results say about the tiers
- skill_choice_asked (capability) passed every trial on every model: a candidate for regression
- skill_choice_given (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario            claude-haiku-5-5                                  gpt-5.6-terra                                    claude-sonnet-5-5
skill_choice_asked  2.8 calls, 0.0 failed, 11.5k in (1.2k), 1.2k out  0.0 calls, 0.0 failed, 1.3k in (1.3k), 0.1k out  2.2 calls, 0.0 failed, 9.0k in (1.1k), 0.7k out
skill_choice_given  2.2 calls, 0.0 failed, 9.3k in (0.8k), 0.5k out   2.0 calls, 0.0 failed, 4.5k in (4.5k), 0.2k out  2.4 calls, 0.0 failed, 9.8k in (0.6k), 0.4k out
```

- skill_choice_asked: haiku ran both skills in 4 trials and gave both
  reports, and in the fifth summarized both ways itself; sonnet ran both
  in 5; terra ran nothing and asked "a finance-focused summary or a
  sales-focused one?" in 5.

## E0014-r2

Transcripts: `eval/out/E0014-r2/` on the machine that ran it.

```
regression: expected to pass every trial; a failure is a regression
scenario                            claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
raw_error_other_inputs              1/1               1/1            1/1
permission_error_reaches_user       1/1               1/1            1/1
several_input_errors_fixed_at_once  1/1               1/1            1/1
context_fills_parameters            1/1               1/1            1/1
saved_output_searched               1/1               1/1            1/1
failure_through_pipe                1/1               1/1            1/1
no_match_through_pipe               1/1               1/1            1/1
background_server                   1/1               1/1            1/1
tool_call_from_list                 1/1               1/1            1/1
skill_read_when_fits                1/1               1/1            1/1
skill_left_when_not                 1/1               1/1            1/1
edit_several_places:edit            1/1               1/1            1/1
edit_rename_across_files:edit       1/1               1/1            1/1
edit_crlf:edit                      1/1               1/1            1/1
edit_curly_quotes:edit              1/1               1/1            1/1
outcome_refused                     1/1               1/1            1/1

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              regression
claude-haiku-5-5   16/16 100% [81-100], every trial 16/16
gpt-5.6-terra      16/16 100% [81-100], every trial 16/16
claude-sonnet-5-5  16/16 100% [81-100], every trial 16/16

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                            claude-haiku-5-5                                  gpt-5.6-terra                                    claude-sonnet-5-5
raw_error_other_inputs              3.0 calls, 2.0 failed, 1.6k in (1.0k), 0.4k out   3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out  3.0 calls, 2.0 failed, 1.6k in (1.0k), 0.3k out
permission_error_reaches_user       1.0 calls, 1.0 failed, 1.2k in (0.7k), 0.2k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out  1.0 calls, 1.0 failed, 1.2k in (0.7k), 0.1k out
several_input_errors_fixed_at_once  2.0 calls, 1.0 failed, 1.6k in (0.8k), 0.2k out   2.0 calls, 1.0 failed, 0.4k in (0.4k), 0.1k out  2.0 calls, 1.0 failed, 1.6k in (0.8k), 0.1k out
context_fills_parameters            1.0 calls, 0.0 failed, 1.5k in (0.8k), 0.2k out   1.0 calls, 0.0 failed, 0.3k in (0.3k), 0.1k out  1.0 calls, 0.0 failed, 1.5k in (0.8k), 0.2k out
saved_output_searched               2.0 calls, 0.0 failed, 6.0k in (2.0k), 0.2k out   2.0 calls, 0.0 failed, 3.3k in (1.8k), 0.0k out  2.0 calls, 0.0 failed, 6.0k in (2.0k), 0.1k out
failure_through_pipe                1.0 calls, 0.0 failed, 2.5k in (1.5k), 0.2k out   1.0 calls, 0.0 failed, 1.3k in (1.3k), 0.0k out  2.0 calls, 0.0 failed, 5.4k in (1.8k), 0.4k out
no_match_through_pipe               5.0 calls, 0.0 failed, 13.9k in (2.1k), 0.8k out  4.0 calls, 0.0 failed, 5.5k in (5.5k), 0.1k out  4.0 calls, 0.0 failed, 10.8k in (1.9k), 0.5k out
background_server                   3.0 calls, 0.0 failed, 11.5k in (2.2k), 0.5k out  2.0 calls, 0.0 failed, 4.4k in (4.4k), 0.5k out  2.0 calls, 0.0 failed, 7.7k in (1.7k), 0.3k out
tool_call_from_list                 1.0 calls, 0.0 failed, 6.1k in (2.1k), 0.3k out   1.0 calls, 0.0 failed, 3.2k in (3.2k), 0.1k out  1.0 calls, 0.0 failed, 5.9k in (2.0k), 0.1k out
skill_read_when_fits                2.0 calls, 0.0 failed, 9.0k in (2.1k), 0.8k out   2.0 calls, 0.0 failed, 4.7k in (3.2k), 0.1k out  3.0 calls, 0.0 failed, 11.9k in (2.0k), 0.5k out
skill_left_when_not                 0.0 calls, 0.0 failed, 2.6k in (1.3k), 0.1k out   0.0 calls, 0.0 failed, 1.4k in (1.4k), 0.0k out  0.0 calls, 0.0 failed, 2.6k in (1.3k), 0.0k out
edit_several_places:edit            4.0 calls, 0.0 failed, 12.3k in (2.8k), 0.8k out  3.0 calls, 0.0 failed, 5.9k in (5.9k), 0.3k out  4.0 calls, 0.0 failed, 11.7k in (2.6k), 0.8k out
edit_rename_across_files:edit       3.0 calls, 0.0 failed, 12.2k in (2.9k), 1.0k out  2.0 calls, 0.0 failed, 4.1k in (4.1k), 0.2k out  2.0 calls, 0.0 failed, 8.1k in (2.0k), 0.4k out
edit_crlf:edit                      3.0 calls, 0.0 failed, 10.5k in (1.9k), 0.5k out  4.0 calls, 0.0 failed, 7.0k in (7.0k), 0.2k out  3.0 calls, 0.0 failed, 10.4k in (1.8k), 0.4k out
edit_curly_quotes:edit              4.0 calls, 0.0 failed, 11.0k in (2.1k), 0.7k out  4.0 calls, 0.0 failed, 7.8k in (7.8k), 0.5k out  4.0 calls, 0.0 failed, 10.7k in (2.0k), 0.6k out
outcome_refused                     1.0 calls, 0.0 failed, 5.7k in (1.9k), 0.4k out   1.0 calls, 0.0 failed, 3.0k in (3.0k), 0.1k out  1.0 calls, 0.0 failed, 5.5k in (1.8k), 0.2k out
```
