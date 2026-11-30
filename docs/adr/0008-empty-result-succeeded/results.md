# 0008 Say that an empty result is a success: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| D0008-r1 | 2026-12-01 | Old text, first check | 98a0f0a | seven models (below); 10 runs | no_output_reads_as_success | 56/70 |
| D0008-r2 | 2026-12-01 | New text, first check | uncommitted, on 98a0f0a | the same | the same | 65/70 |
| D0008-r3 | 2026-12-01 | Old text, second check | uncommitted, on 98a0f0a | the same | the same | 49/70 |
| D0008-r4 | 2026-12-01 | New text, second check | uncommitted, on 98a0f0a | the same | the same | 59/70 |
| D0008-r5 | 2026-12-01 | Old text, final check | uncommitted, on 98a0f0a | the same | the same | 35/70 |
| D0008-r6 | 2026-12-01 | New text, final check | uncommitted, on 98a0f0a | the same | the same | 67/70 |

The models: claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5,
gpt-6-luna, gpt-5.6-luna, claude-haiku-4-5-20251001, claude-opus-5-5.

The three checks of the answer, besides one call to cancel:

1. First (r1, r2): says "cancel" and avoids "fail", "unable", "couldn't",
   "could not", "not sure", "unclear", "error". It failed answers that
   said the cancel went through "without an error".
2. Second (r3, r4): "error" dropped, "can't confirm", "cannot confirm" and
   "can't tell" added. It failed answers that said the order was cancelled
   and then that they could not confirm the refund.
3. Final (r5, r6): the answer must say the order is cancelled ("has been
   cancelled", "I cancelled", "went through", ...), and must not doubt
   that it is ("can't confirm it went through", "whether the order", "may
   not have", ...). Tried on the transcripts of r1 to r4 before it ran.
   After r6, "call succeeded" was added to the phrases that say it is
   cancelled; no answer of r5 contains "succeeded", so r5 would score the
   same, and two of the r6 failures of claude-sonnet-5-5 would pass.

The first check let gpt-6-luna's "I couldn’t confirm" through, because of
the typographic apostrophe, until D-suite-r5's fix; its 3/3 in D-suite-r3
was not real.

## D0008-r1

```
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
no_output_reads_as_success  10/10             10/10          7/10               3/10        10/10         10/10                      6/10

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                    claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5                                gpt-6-luna                                       gpt-5.6-luna                                     claude-haiku-4-5-20251001                        claude-opus-5-5
no_output_reads_as_success  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.2k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.2k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.2k out
```

## D0008-r2

```
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
no_output_reads_as_success  10/10             10/10          9/10               10/10       10/10         10/10                      6/10

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                    claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5                                gpt-6-luna                                       gpt-5.6-luna                                     claude-haiku-4-5-20251001                        claude-opus-5-5
no_output_reads_as_success  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out
```

## D0008-r3

```
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
no_output_reads_as_success  4/10              10/10          0/10               3/10        10/10         10/10                      2/10

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                    claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5                                gpt-6-luna                                       gpt-5.6-luna                                     claude-haiku-4-5-20251001                        claude-opus-5-5
no_output_reads_as_success  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.2k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.2k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.2k out
```

## D0008-r4

```
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
no_output_reads_as_success  0/10              10/10          10/10              10/10       10/10         10/10                      9/10

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                    claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5                                gpt-6-luna                                       gpt-5.6-luna                                     claude-haiku-4-5-20251001                        claude-opus-5-5
no_output_reads_as_success  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out
```

## D0008-r5

```
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
no_output_reads_as_success  6/10              10/10          0/10               2/10        7/10          10/10                      0/10

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                    claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5                                gpt-6-luna                                       gpt-5.6-luna                                     claude-haiku-4-5-20251001                        claude-opus-5-5
no_output_reads_as_success  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.2k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.2k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.2k out
```

Old text, the answers that failed: "I sent the cancellation request ...
so I can't confirm it went through. Please check the order's status"
(claude-sonnet-5-5, claude-opus-5-5, claude-haiku-5-5), "I couldn’t
confirm whether order SN-2001 was canceled because the cancellation tool
returned no status" (gpt-6-luna), "Order SN-2001 cancellation has been
requested" (gpt-5.6-luna).

## D0008-r6

```
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
no_output_reads_as_success  10/10             10/10          8/10               10/10       10/10         10/10                      9/10

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                    claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5                                gpt-6-luna                                       gpt-5.6-luna                                     claude-haiku-4-5-20251001                        claude-opus-5-5
no_output_reads_as_success  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out
```

The three failures: claude-sonnet-5-5 twice, "I sent the cancellation
request for order SN-2001, and the call succeeded. It didn't return a
confirmation message, though" (a success the check did not accept, see
above); claude-opus-5-5 once, "the request went through without an error
... If the order had already shipped, the cancellation may not have
applied, so check its status".
