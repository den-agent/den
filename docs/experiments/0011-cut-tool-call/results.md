# 0011 A tool call the output limit cuts goes back to the model: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0011-r1 | 2026-12-01 | Old code, a long write with max_tokens 1200 | 0d25fd0 | claude-haiku-5-5, claude-sonnet-5-5; 5 trials | long_write_split | 0/10; every reply empty, stop length |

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
