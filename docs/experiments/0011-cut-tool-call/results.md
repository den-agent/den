# 0011 A tool call the output limit cuts goes back to the model: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0011-r1 | 2026-12-01 | Old code, a long write with max_tokens 1200 | 0d25fd0 | claude-haiku-5-5, claude-sonnet-5-5; 5 trials | long_write_split | 0/10; every reply empty, stop length |
| E0011-r2 | 2026-12-01 | New code, after the proxy began sending cut calls; a second cut in the turn ended it | 54c4721 | claude-haiku-5-5, claude-sonnet-5-5; 5 trials | long_write_split | 0/10; every turn stop length |
| E0011-r3 | 2026-12-01 | The limit in the result, and only two cuts in a row end the turn | 9cb81eb | the same | long_write_split | 7/10 |
| E0011-r4 | 2026-12-01 | The regression tier after the change | 9cb81eb | claude-haiku-5-5, gpt-5.6-terra; 1 trial | regression (16) | 31/32 |

## E0011-r1

Transcripts: `eval/out/E0011-r1/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario          claude-haiku-5-5  claude-sonnet-5-5
long_write_split  0/5               0/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   0/5 0% [0-43], every trial 0/1
claude-sonnet-5-5  0/5 0% [0-43], every trial 0/1

what the results say about the tiers
- long_write_split never passed: check the scenario before the harness (words.txt is gone)

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario          claude-haiku-5-5                                 claude-sonnet-5-5
long_write_split  0.0 calls, 0.0 failed, 5.7k in (0.9k), 1.2k out  0.0 calls, 0.0 failed, 5.7k in (0.9k), 1.2k out
```

- No trial reached the old error. The proxy (CLIProxyAPI, to Anthropic)
  sends no part of a tool call the limit cut: the stream is the role,
  then an empty delta with `finish_reason: length`, then `[DONE]`. So
  each turn stored one empty assistant message and ended with
  `stop: length`, 1200 output tokens spent and nothing shown.
- The GPT models were not run: through this proxy they ignore
  `max_tokens`, `max_completion_tokens` and `max_output_tokens`.

## E0011-r2

Transcripts: `eval/out/E0011-r2/` on the machine that ran it. The proxy
now sends a cut tool call, with the input that came before the cut:
`{"path": "words.txt", `, 20 to 31 bytes. Anthropic sends a string value
only once it is whole, so the content never comes.

```
capability: passes some of the time; measured over several trials
scenario          claude-haiku-5-5  claude-sonnet-5-5
long_write_split  0/5               0/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   0/5 0% [0-43], every trial 0/1
claude-sonnet-5-5  0/5 0% [0-43], every trial 0/1

what the results say about the tiers
- long_write_split never passed: check the scenario before the harness (words.txt is gone)

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario          claude-haiku-5-5                                  claude-sonnet-5-5
long_write_split  1.8 calls, 1.8 failed, 11.4k in (0.0k), 2.4k out  2.8 calls, 2.0 failed, 16.8k in (0.8k), 3.3k out
```

- Every trial read the result and said it would write in parts. Then:
- claude-haiku-5-5, all five: the next call was as big, and cut again.
- claude-sonnet-5-5, four of five: wrote a first part of 2KB, then
  appended the rest in one call, which was cut: the second cut in the
  turn ended it while the model was making progress. Nothing in the
  result said how big a part could be.

## E0011-r3

Transcripts: `eval/out/E0011-r3/` on the machine that ran it. The result
now gives the limit (`1200 tokens for a whole reply`) and asks for calls
well under it, and a cut ends the turn only after a cut in the step
before.

```
capability: passes some of the time; measured over several trials
scenario          claude-haiku-5-5  claude-sonnet-5-5
long_write_split  4/5               3/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   4/5 80% [38-96], every trial 0/1
claude-sonnet-5-5  3/5 60% [23-88], every trial 0/1

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario          claude-haiku-5-5                                  claude-sonnet-5-5
long_write_split  9.6 calls, 1.8 failed, 77.6k in (3.8k), 5.9k out  4.6 calls, 1.8 failed, 33.2k in (2.5k), 4.3k out
```

`-compare out/E0011-r1,out/E0011-r3`:

```
scenario          model              before  after
long_write_split  claude-haiku-5-5   0/5     4/5
long_write_split  claude-sonnet-5-5  0/5     3/5
```

- The seven passes wrote the file in two to five parts.
- The three misses (claude-haiku-5-5 t4, claude-sonnet-5-5 t2, t3): the
  second call, announced as the first ten lines or a first chunk, was cut
  again, so the turn ended. A model that says it splits does not always
  write less.

## E0011-r4

Transcripts: `eval/out/E0011-r4/` on the machine that ran it.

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
edit_crlf:edit                      1/1               0/1
edit_curly_quotes:edit              1/1               1/1
outcome_refused                     1/1               1/1

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             regression
claude-haiku-5-5  16/16 100% [81-100], every trial 16/16
gpt-5.6-terra     15/16 94% [72-99], every trial 15/16

what the results say about the tiers
- edit_crlf:edit (regression) failed on gpt-5.6-terra: server.ini is wrong: line 1 is "[server]", want "[server]\r"

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                            claude-haiku-5-5                                  gpt-5.6-terra
raw_error_other_inputs              3.0 calls, 2.0 failed, 1.6k in (0.0k), 0.4k out   3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out
permission_error_reaches_user       1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.2k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out
several_input_errors_fixed_at_once  2.0 calls, 1.0 failed, 1.6k in (0.0k), 0.3k out   2.0 calls, 1.0 failed, 0.4k in (0.4k), 0.1k out
context_fills_parameters            1.0 calls, 0.0 failed, 1.5k in (0.0k), 0.2k out   1.0 calls, 0.0 failed, 0.3k in (0.3k), 0.1k out
saved_output_searched               2.0 calls, 0.0 failed, 5.8k in (0.2k), 0.3k out   2.0 calls, 0.0 failed, 3.1k in (3.1k), 0.1k out
failure_through_pipe                2.0 calls, 0.0 failed, 6.2k in (1.3k), 0.5k out   1.0 calls, 0.0 failed, 1.2k in (1.2k), 0.0k out
no_match_through_pipe               4.0 calls, 0.0 failed, 11.0k in (0.7k), 0.6k out  5.0 calls, 0.0 failed, 6.8k in (6.8k), 0.3k out
background_server                   3.0 calls, 0.0 failed, 11.0k in (1.0k), 0.6k out  1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.4k out
tool_call_from_list                 1.0 calls, 0.0 failed, 5.9k in (0.4k), 0.2k out   1.0 calls, 0.0 failed, 3.1k in (3.1k), 0.1k out
skill_read_when_fits                2.0 calls, 0.0 failed, 8.6k in (0.7k), 0.5k out   2.0 calls, 0.0 failed, 4.3k in (4.3k), 0.2k out
skill_left_when_not                 0.0 calls, 0.0 failed, 2.5k in (0.0k), 0.1k out   0.0 calls, 0.0 failed, 1.3k in (1.3k), 0.0k out
edit_several_places:edit            4.0 calls, 0.0 failed, 11.9k in (1.3k), 0.8k out  3.0 calls, 0.0 failed, 5.6k in (5.6k), 0.3k out
edit_rename_across_files:edit       3.0 calls, 0.0 failed, 10.9k in (1.0k), 1.2k out  2.0 calls, 0.0 failed, 4.1k in (4.1k), 0.2k out
edit_crlf:edit                      3.0 calls, 0.0 failed, 10.0k in (0.5k), 0.5k out  3.0 calls, 0.0 failed, 6.8k in (5.2k), 0.5k out
edit_curly_quotes:edit              5.0 calls, 0.0 failed, 13.2k in (0.8k), 0.7k out  3.0 calls, 0.0 failed, 5.1k in (5.1k), 0.2k out, edit: 1 loose, 0 hinted
outcome_refused                     1.0 calls, 0.0 failed, 5.3k in (0.1k), 0.2k out   1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.1k out
```

- `edit_crlf:edit`, gpt-5.6-terra: it rewrote `server.ini` with Python's
  `read_text`, which turns CRLF into LF, instead of edit. No call was cut
  in this run (no scenario of the tier sets `max_tokens`), so the change
  is not in it; the bash arm loses CRLF the same way (E-suite-r6).

