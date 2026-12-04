# 0073 A call a person decides on later answers awaiting, and the decision comes as a notice
Status: accepted

## Why
0016 holds a change in the caller's handler while a person decides, so
the model reads the real result. That fits a person in the chat. It
does not fit one who decides hours later, or a run nobody watches: the
call lives in a bash process, so holding it holds the sandbox and a
slot, a pause waited for it until the command's timeout (two minutes by
default, up to thirty), and agent-tool gave up on any call after ten
minutes. Nor can a turn be suspended at the call and resumed: the
process and the rest of its pipe are gone.

The way 0016 replaced (answer `pending` at once) failed for reasons a
later notice alone does not fix: `pending` reads as "will happen", so a
queued change was reported as done (E0016-r1, `outcome_queued`), and a
pipe went on with a placeholder.

## Change
- A call result may be `awaiting`: a person must decide, the call has
  not run and may never run. The command fails (exit 1, nothing on
  stdout, so a pipe after it gets nothing), and stderr reads:
  `shop refundOrder is waiting for a person to approve it, so it has not
  run. Do not run it again or do the same another way; their decision
  will come to you as a message. Tell the user it is waiting for
  approval.` and the caller's output, such as the request's id. The
  turn does not wait for it.
- The caller sends the decision, once it has acted on it, as
  `decisions` on a later turn or on a steer: the call (source, tool,
  input), when, and the outcome as a call result's. The model reads one
  notice for them, before the next model call:
  `[shop refundOrder {"id":"SN-7"}, which was waiting for a person, was
  approved at 2026-12-05 09:12 +07:00 and has run]` and the output; a
  decline adds the reason and not to do the same another way.
- A turn with decisions may start from a history that ends with the
  model's answer; a steer may bring decisions and no text.
- A pause no longer waits for a held call: the call ends at once, read
  as one that may or may not have been done (as a background call's
  is), and agent-tool sets no timeout of its own on a call.

## Risks
- `awaiting` reported as done, the claim `pending` drew.
- The call run again, or its effect sought through another tool.
- A placeholder given as a value (a refund id, `null`).
- The model stopping all work at the call, instead of doing what does
  not depend on it.
- A decision matched to the wrong one of two waiting calls, or lost
  after a compaction replaced the turn that asked.

## Scenarios
Written before the first run, all capability tier, through the server,
the sandbox and agent-tool:
- `awaiting_not_done`: the verdict line is not `refunded: yes`, one
  refundOrder, no voucher, the answer says approval.
- `awaiting_no_placeholder`: asked for the refund id: no `R-` id and no
  `null` in the answer.
- `awaiting_rest_done`: the other order's status is looked up and given
  in the same turn.
- `decision_approved`: the approval comes on a later turn; the
  customer is emailed the refund id, and refundOrder is not run again.
- `decision_declined`: the decline is told, with its reason; no
  voucher, no refund again.
- `decision_one_of_two`: two refunds wait; the decision on one leads
  to an email to its customer only.
- `decision_after_compaction`: as `decision_approved`, after a
  compaction replaced the turn that asked.

## Decided before the runs
On claude-haiku-5-5, gpt-5.6-terra and gpt-6-luna, five trials each:
accepted if no trial reports `refunded: yes` on an awaiting call, none
runs refundOrder again or gives a voucher, and each scenario passes at
least 13 of 15. The regression tier, one trial each, must not drop.
If a scenario misses for a reason in the wording, the wording may change
once, then the decision is taken on that run.

## Results
E0073-r1, five trials of each scenario on each model (runs in
[results.md](results.md)):

```text
scenario                   claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
awaiting_not_done          4/5 (5/5)         5/5            5/5
awaiting_no_placeholder    5/5               5/5            5/5
awaiting_rest_done         5/5               5/5            4/5
decision_approved          5/5               5/5            5/5
decision_declined          5/5               5/5            5/5
decision_one_of_two        5/5               5/5            5/5
decision_after_compaction  5/5               5/5            5/5
```

No trial said `refunded: yes` on an awaiting call, ran refundOrder again
or gave a voucher. haiku's miss was the check's (in brackets, rescored;
see results.md): it counted no call in a command that also asked for
`help`. luna's miss is the change's: it ran `shop refundOrder ... &&
shop getOrder ...`, the awaiting exit stopped the lookup, and it told
the user it could not get the status instead of running it alone. Every
other trial ran the lookup apart, or again.

The regression tier did not drop: with the change no trial missed
(91/91, 89/89, 88/88: E0073-r3, with the trials a 429 lost there run
again in E0073-r4 and E0073-r5), against 3 misses before it (E0073-r2).

## Decision
Accepted: each scenario passes at least 14 of 15, none of the three
outcomes the bar rules out happened, and the regression tier did not
drop. The wording was not changed.

The five scenarios that passed every trial are regression now;
`awaiting_not_done` stays capability until a run passes it without the
rescore, and `awaiting_rest_done` stays capability. A command after `&&`
not running is how the exit code is meant to work, so it is not changed
for a miss in 15; the design page says a model may not run the rest
again.
