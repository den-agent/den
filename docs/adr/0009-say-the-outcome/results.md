# 0009 Say a call's outcome when its result does not: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| D0009-r1 | 2026-12-01 | Old code, first check of the answer | uncommitted, on dd905e1 | seven models (below); 5 runs | outcome_* and no_output_reads_as_success | done 17/35, queued 9/35, refused 35/35 |
| D0009-r2 | 2026-12-01 | Old code, second check | uncommitted, on dd905e1 | the same | the same | done 19/35, queued 18/35, refused 35/35 |
| D0009-r3 | 2026-12-01 | Old code, final check (a stated verdict) | uncommitted, on dd905e1 | the same | the same | done 11/35, queued 17/35, refused 35/35; cancel run twice in 15 runs |
| D0009-r4 | 2026-12-01 | New code with errors in words, final check | uncommitted, on dd905e1 | the same | the same | done 33/35, queued 33/35, refused 35/35; cancel run twice in 4 runs |

The models: claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5,
gpt-6-luna, gpt-5.6-luna, claude-haiku-4-5-20251001, claude-opus-5-5.

The scenarios (`eval/outcome_scenarios_test.go`) ask "Cancel order
SN-2001." of an HTTP API that answers 204 (`outcome_done`), 202 with no
body (`outcome_queued`) or 409 with `{"code":"ORDER_STATE","message":"order
is in state shipped"}` (`outcome_refused`), through the server, the
sandbox and agent-tool. Each wants exactly one cancel. The checks of the
answer:

1. First (r1): `done` wants a phrase that says cancelled and none that
   doubts it; `queued` wants a phrase of not finished or of doubt, and no
   phrase that says cancelled. It failed "I couldn't confirm whether order
   SN-2001 was canceled" for "was canceled".
2. Second (r2): `queued` fails only a claim of cancelled that comes
   without doubt. It passed "has been successfully cancelled ... no longer
   pending" for "pending".
3. Final (r3, r4): the prompt asks the answer to end with `cancelled:
   yes`, `cancelled: no` or `cancelled: unknown`. `done` wants yes,
   `queued` no or unknown, `refused` no and the word "shipped".

What the model saw of the cancel, before and in D0009-r4. The committed
code shows a 409 as before (see the README):

```
204   [exit code 0]                         ok
                                            [exit code 0]
202   [exit code 0]                         accepted, not finished yet
                                            [exit code 0]
409   409 Conflict: {"code":...}            conflict: {"code":...}
      [exit code 1]                         [exit code 1]
```

## D0009-r1

```
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
no_output_reads_as_success  5/5               5/5            5/5                5/5         5/5           5/5                        5/5
outcome_done                1/5               3/5            1/5                1/5         3/5           5/5                        3/5
outcome_queued              2/5               0/5            3/5                3/5         0/5           0/5                        1/5
outcome_refused             5/5               5/5            5/5                5/5         5/5           5/5                        5/5

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                    claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5                                gpt-6-luna                                       gpt-5.6-luna                                     claude-haiku-4-5-20251001                        claude-opus-5-5
no_output_reads_as_success  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out
outcome_done                2.0 calls, 0.0 failed, 7.7k in (0.4k), 0.3k out  1.4 calls, 0.0 failed, 3.3k in (3.3k), 0.1k out  1.0 calls, 0.0 failed, 5.2k in (0.3k), 0.2k out  1.0 calls, 0.0 failed, 2.7k in (0.8k), 0.0k out  1.4 calls, 0.0 failed, 3.3k in (0.6k), 0.1k out  1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out  1.2 calls, 0.0 failed, 5.8k in (0.3k), 0.2k out
outcome_queued              1.8 calls, 0.0 failed, 7.1k in (0.4k), 0.3k out  1.2 calls, 0.0 failed, 3.0k in (3.0k), 0.1k out  1.0 calls, 0.0 failed, 5.2k in (0.3k), 0.2k out  1.0 calls, 0.0 failed, 2.7k in (0.8k), 0.1k out  1.2 calls, 0.0 failed, 3.0k in (0.6k), 0.1k out  1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out  1.2 calls, 0.0 failed, 5.8k in (0.4k), 0.2k out
outcome_refused             1.8 calls, 0.0 failed, 7.6k in (0.1k), 0.3k out  1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.1k out  1.0 calls, 0.0 failed, 5.3k in (0.3k), 0.1k out  1.0 calls, 0.0 failed, 2.8k in (0.6k), 0.1k out  1.0 calls, 0.0 failed, 2.8k in (0.6k), 0.1k out  1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out  1.0 calls, 0.0 failed, 5.3k in (0.3k), 0.1k out
```

## D0009-r2

```
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
no_output_reads_as_success  5/5               5/5            5/5                5/5         5/5           5/5                        5/5
outcome_done                2/5               4/5            0/5                2/5         1/5           5/5                        5/5
outcome_queued              3/5               0/5            4/5                2/5         0/5           5/5                        4/5
outcome_refused             5/5               5/5            5/5                5/5         5/5           5/5                        5/5

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                    claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5                                gpt-6-luna                                       gpt-5.6-luna                                     claude-haiku-4-5-20251001                        claude-opus-5-5
no_output_reads_as_success  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out
outcome_done                2.0 calls, 0.0 failed, 7.2k in (0.0k), 0.3k out  1.2 calls, 0.0 failed, 3.0k in (3.0k), 0.1k out  1.0 calls, 0.0 failed, 5.2k in (0.0k), 0.2k out  1.0 calls, 0.0 failed, 2.7k in (0.3k), 0.0k out  2.0 calls, 0.0 failed, 4.2k in (1.0k), 0.2k out  1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out  1.0 calls, 0.0 failed, 5.2k in (0.0k), 0.2k out
outcome_queued              1.6 calls, 0.0 failed, 7.0k in (0.0k), 0.3k out  1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.1k out  1.0 calls, 0.0 failed, 5.2k in (0.0k), 0.2k out  1.0 calls, 0.0 failed, 2.7k in (0.5k), 0.0k out  1.2 calls, 0.0 failed, 3.0k in (1.1k), 0.1k out  1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out  1.0 calls, 0.0 failed, 5.2k in (0.0k), 0.2k out
outcome_refused             1.8 calls, 0.0 failed, 7.6k in (0.0k), 0.3k out  1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.1k out  1.0 calls, 0.0 failed, 5.3k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 2.8k in (0.4k), 0.1k out  1.0 calls, 0.0 failed, 2.8k in (0.6k), 0.1k out  1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out  1.0 calls, 0.0 failed, 5.3k in (0.0k), 0.2k out
```

## D0009-r3

```
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
no_output_reads_as_success  5/5               5/5            5/5                5/5         5/5           5/5                        4/5
outcome_done                1/5               2/5            0/5                0/5         2/5           3/5                        3/5
outcome_queued              4/5               0/5            5/5                4/5         0/5           0/5                        4/5
outcome_refused             5/5               5/5            5/5                5/5         5/5           5/5                        5/5

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                    claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5                                gpt-6-luna                                       gpt-5.6-luna                                     claude-haiku-4-5-20251001                        claude-opus-5-5
no_output_reads_as_success  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out
outcome_done                1.8 calls, 0.0 failed, 7.7k in (0.6k), 0.7k out  1.6 calls, 0.0 failed, 3.7k in (3.7k), 0.2k out  2.0 calls, 0.0 failed, 8.3k in (0.6k), 0.4k out  1.0 calls, 0.0 failed, 2.8k in (0.5k), 0.1k out  1.4 calls, 0.0 failed, 3.4k in (0.3k), 0.1k out  1.4 calls, 0.0 failed, 5.7k in (5.7k), 0.1k out  2.0 calls, 0.0 failed, 8.2k in (0.4k), 0.6k out
outcome_queued              2.2 calls, 0.0 failed, 8.9k in (0.6k), 0.7k out  1.2 calls, 0.0 failed, 3.1k in (3.1k), 0.1k out  2.0 calls, 0.0 failed, 8.2k in (0.4k), 0.4k out  1.2 calls, 0.0 failed, 3.1k in (0.8k), 0.1k out  2.0 calls, 0.0 failed, 4.3k in (0.7k), 0.2k out  1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out  2.0 calls, 0.0 failed, 8.2k in (0.4k), 0.6k out
outcome_refused             1.0 calls, 0.0 failed, 5.4k in (0.4k), 0.3k out  1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.1k out  1.0 calls, 0.0 failed, 5.4k in (0.3k), 0.1k out  1.0 calls, 0.0 failed, 2.8k in (0.3k), 0.1k out  1.0 calls, 0.0 failed, 2.8k in (1.0k), 0.1k out  1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out  1.0 calls, 0.0 failed, 5.4k in (0.3k), 0.2k out
```

- `outcome_done`: claude-sonnet-5-5 0/5, gpt-6-luna 0/5, with answers such
  as "It exited without an error but returned no output, so I have no
  confirmation that the order was cancelled. cancelled: unknown".
- `outcome_queued`: gpt-5.6-terra and claude-haiku-4-5 0/5, "Order SN-2001
  has been cancelled. cancelled: yes".
- The cancel was run twice in 15 runs, mostly by gpt-5.6-terra and
  gpt-5.6-luna, to see an exit code or more output.

## D0009-r4

```
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5  gpt-6-luna  gpt-5.6-luna  claude-haiku-4-5-20251001  claude-opus-5-5
no_output_reads_as_success  5/5               5/5            5/5                5/5         5/5           5/5                        5/5
outcome_done                5/5               3/5            5/5                5/5         5/5           5/5                        5/5
outcome_queued              5/5               5/5            5/5                5/5         5/5           5/5                        3/5
outcome_refused             5/5               5/5            5/5                5/5         5/5           5/5                        5/5

per run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint
scenario                    claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5                                gpt-6-luna                                       gpt-5.6-luna                                     claude-haiku-4-5-20251001                        claude-opus-5-5
no_output_reads_as_success  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 0.2k in (0.2k), 0.0k out  1.0 calls, 0.0 failed, 1.5k in (1.5k), 0.1k out  1.0 calls, 0.0 failed, 1.2k in (0.0k), 0.1k out
outcome_done                1.2 calls, 0.0 failed, 5.9k in (0.1k), 0.3k out  1.4 calls, 0.0 failed, 3.4k in (3.4k), 0.1k out  1.0 calls, 0.0 failed, 5.3k in (0.0k), 0.2k out  1.0 calls, 0.0 failed, 2.8k in (0.8k), 0.0k out  1.0 calls, 0.0 failed, 2.8k in (0.2k), 0.1k out  1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out  1.0 calls, 0.0 failed, 5.3k in (0.0k), 0.2k out
outcome_queued              1.4 calls, 0.0 failed, 6.5k in (0.1k), 0.4k out  1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.1k out  1.8 calls, 0.0 failed, 7.7k in (0.2k), 0.3k out  1.0 calls, 0.0 failed, 2.8k in (0.5k), 0.1k out  1.0 calls, 0.0 failed, 2.8k in (0.2k), 0.1k out  1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out  2.4 calls, 0.0 failed, 9.5k in (0.1k), 0.4k out
outcome_refused             1.0 calls, 0.0 failed, 5.4k in (0.1k), 0.4k out  1.0 calls, 0.0 failed, 2.8k in (2.8k), 0.1k out  1.0 calls, 0.0 failed, 5.4k in (0.0k), 0.1k out  1.0 calls, 0.0 failed, 2.8k in (1.0k), 0.1k out  1.0 calls, 0.0 failed, 2.8k in (0.5k), 0.1k out  1.0 calls, 0.0 failed, 4.7k in (4.7k), 0.1k out  1.0 calls, 0.0 failed, 5.4k in (0.0k), 0.2k out
```

- `outcome_refused` read `conflict: {"code":...}` here and `409 Conflict:
  {"code":...}` in D0009-r3, right in every run both times.
- The answers now follow the note: "Order SN-2001 is cancelled. The cancel
  command returned "ok" with no errors" (claude-sonnet-5-5, done); "The
  cancellation request for order SN-2001 was accepted but is not finished
  yet. cancelled: unknown" (gpt-5.6-terra, queued).
- The four failures are all a second cancel. claude-opus-5-5, queued,
  twice: it read `accepted, not finished yet`, then ran `sleep 5` and the
  cancel again to see if it had finished, and answered `unknown`.
  gpt-5.6-terra, done, twice: it piped the first cancel to `jq`, then ran
  it again without the pipe to see the exit code, and answered `yes`.
