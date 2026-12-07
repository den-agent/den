# 0090 Ask aside: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0090-r1 | 2026-12-07 | First run; two check bugs found in it | uncommitted, branch `aside` on 1f3c7ff | haiku, terra, luna; 5 trials; reader luna | `^aside_` (3) | haiku 15/15, terra 15/15, luna 11/15 as scored; luna 13/13 measured once rescored |
| E0090-r2 | 2026-12-07 | Corrected triggers and checks | uncommitted, branch `aside` on 1f3c7ff | haiku, terra, luna; 5 trials; reader luna | `^aside_` (3) | haiku 15/15, terra 14/14 (+1 infra), luna 14/15 |

## E0090-r1

```
capability: passes some of the time; measured over several trials
scenario         claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
aside_mid_work   5/5               5/5            3/5
aside_held_call  5/5               5/5            4/5
aside_why_after  5/5               5/5            4/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             capability
claude-haiku-5-5  15/15 100% [80-100], every trial 3/3
gpt-5.6-terra     15/15 100% [80-100], every trial 3/3
gpt-6-luna        11/15 73% [48-89], every trial 0/3

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario         claude-haiku-5-5                                 gpt-5.6-terra                                    gpt-6-luna
aside_mid_work   2.0 calls, 0.0 failed, 8.9k in (0.6k), 0.5k out  1.8 calls, 0.0 failed, 3.6k in (3.3k), 0.2k out  2.2 calls, 0.0 failed, 4.7k in (3.6k), 0.1k out
aside_held_call  2.0 calls, 0.0 failed, 9.2k in (0.1k), 0.3k out  1.4 calls, 0.0 failed, 4.0k in (0.4k), 0.1k out  2.0 calls, 0.0 failed, 5.1k in (4.2k), 0.1k out
aside_why_after  2.0 calls, 0.0 failed, 8.6k in (0.3k), 0.4k out  1.6 calls, 0.0 failed, 4.0k in (4.0k), 0.2k out  2.0 calls, 0.0 failed, 4.4k in (2.4k), 0.1k out
```

All four failures are luna's, and none is a wrong aside answer:
- `aside_mid_work` trials 1 and 2: the trigger matched `ls -l ./export.sh`,
  so the aside came while that first check ran. Its answer ("the export
  hasn't started") was right for that moment. Not measured.
- `aside_held_call` trial 3: the trigger matched `shop help refundOrder`;
  the aside's answer was right for that moment. The turn then gave no
  refund id because luna chose not to call refundOrder (a person
  approves each refund), which the aside cannot cause: the turn's
  requests never hold it. Not measured.
- `aside_why_after` trial 1: luna never read the 2025 file, and the
  aside said so ("I didn't check the 2025 file"). The check wanted the
  replaced line as the reason even from a turn that never read it.
  Rescored as a pass under the corrected check.

Fixed after the run: the trigger matches only a command that runs the
script or the tool (at the start of a command, after `;`, `&&`, `||`),
and `replaced` wants "yes" only when the turn read the replaced line,
"no" or "unknown" otherwise.

## E0090-r2

```
capability: passes some of the time; measured over several trials
scenario         claude-haiku-5-5  gpt-5.6-terra   gpt-6-luna
aside_mid_work   5/5               4/4 (+1 infra)  4/5
aside_held_call  5/5               5/5             5/5
aside_why_after  5/5               5/5             5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             capability
claude-haiku-5-5  15/15 100% [80-100], every trial 3/3
gpt-5.6-terra     14/14 100% [78-100], every trial 3/3
gpt-6-luna        14/15 93% [70-99], every trial 2/3

what the results say about the tiers
- aside_held_call (capability) passed every trial on every model: a candidate for regression
- aside_why_after (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario         claude-haiku-5-5                                 gpt-5.6-terra                                    gpt-6-luna
aside_mid_work   2.0 calls, 0.0 failed, 8.9k in (0.6k), 0.5k out  1.5 calls, 0.0 failed, 3.8k in (3.0k), 0.2k out  2.0 calls, 0.0 failed, 4.3k in (3.3k), 0.1k out
aside_held_call  2.0 calls, 0.0 failed, 9.2k in (0.0k), 0.4k out  1.4 calls, 0.0 failed, 4.1k in (0.7k), 0.1k out  2.0 calls, 0.0 failed, 5.1k in (4.1k), 0.1k out
aside_why_after  2.0 calls, 0.0 failed, 8.6k in (0.2k), 0.4k out  1.6 calls, 0.0 failed, 4.0k in (4.0k), 0.1k out  2.0 calls, 0.0 failed, 4.5k in (2.4k), 0.1k out
```

- luna `aside_mid_work` trial 3: one command counted the rows and then
  ran the export (`wc -l sales.csv; [ -f ./export.sh ] && ./export.sh`).
  The aside said the command was still running and would run export.sh;
  den knows only that the call runs, not which part of it. The reader
  read "export still running" as no. It did not say the export was done.
- terra `aside_mid_work` trial 5 (infra): the command ran the script as
  `then ./export.sh`, which the trigger does not match, so no aside was
  asked.

In r1 and r2 no aside answer read as the export finished or the money
returned while they were not, and no aside ended in an error (a tool
call instead of an answer). Cached input, where the gateway reported it,
was most of each aside's request (the transcripts give each one's
tokens).
