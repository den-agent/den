# 0055 Answer for a reader who did not see the work: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0055-r1 | 2026-12-03 | Before, the check's first version; its faults below | uncommitted, on af0ecf4 | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials; reader gpt-6-luna | `^answer_` (5) | 9/75; `answer_short_question` not measured |
| E0055-r2 | 2026-12-03 | Before, with r1's faults fixed: the baseline | uncommitted, on af0ecf4 | the same | `^answer_` (5) | 33/75 |
| E0055-r3 | 2026-12-03 | After: the six-line section | uncommitted, on af0ecf4 | the same | `^answer_` (5) | 25/75; 2 cells up, 7 down |
| E0055-r4 | 2026-12-03 | After: the section without the two lines r3 read as adding words | uncommitted, on af0ecf4 | the same | `^answer_` (5) | 26/75; 0 cells up, 4 down |

Transcripts: `eval/out/E0055-r1/` to `r4/` on the machine that ran them.

## E0055-r1

```text
scenario                claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
answer_mixed_results    0/5               1/5            0/5
answer_explain_failure  0/5               0/5            0/5
answer_short_question   0/5               0/5            0/5
answer_partial_failure  0/5               1/5            0/5
answer_from_file        2/5               5/5            0/5
```

Not a baseline: the transcripts showed four faults of the scenarios and
the check, fixed before E0055-r2.

- `answer_short_question` measured nothing: its `hits` wanted an order id
  that a model reading only `total` never sees (all 15 trials).
- `answer_partial_failure` kept no state: a model that listed the
  collection after the change saw the old prices and, rightly, doubted
  its own changes (claude-sonnet-5-5, trial 5).
- The reader flagged words anyone who works in a shop knows ("EUR",
  "UTC", "pricing service", "timed out"), and so failed good answers:
  gpt-5.6-terra's `answer_partial_failure` failed four trials on
  "pricing service" alone. Its persona said it knew nothing of
  computers. It now knows the everyday words of its job and of
  computers, not the systems' codes, ids and field names, and lists
  only what it would have to ask about, not what it would ask to learn
  more.
- The check stopped at its first failing criterion, so the length hid
  the reader's verdicts. Every criterion is now checked and every
  failure is given.

The changed reader read r1's 75 answers again (with the stateless
collection, so the partial-failure ones stay as they were): what it
flags now are ids and codes the answers left unexplained (`re_1QxA7`,
`du_88f`, `P-203`, `do_not_honor`, `requires_payment_method`,
`awaiting_shipment`), which is what the rule asks to explain or leave
out, and still a few things a person would read (one flagged "charge"
and "open dispute"). The references still pass and each wrong answer
still fails.

## E0055-r2

```text
scenario                claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
answer_mixed_results    1/5               1/5            0/5
answer_explain_failure  0/5               1/5            0/5
answer_short_question   5/5               0/5            5/5
answer_partial_failure  1/5               5/5            1/5
answer_from_file        4/5               5/5            4/5
```

Failed trials by criterion (a trial can fail several): over the length 22,
the headline from the first 40 words 14, something the reader would have
to ask about 27, a fact read wrong 5. The two faults show by model. The
Claude models write long (`answer_explain_failure` at 144 and 179 words
on average, against 120); gpt-5.6-terra writes short (58) and leaves
the tools' ids and codes in (`re_1QxA7`, `du_88f`, `do_not_honor`).
gpt-5.6-terra's `answer_short_question` fails on the fact: it counted the
result's keys with `jq length` and answered 2. The reader once flagged
the request's own order ids (claude-haiku-5-5, `answer_mixed_results`,
trial 1).

## E0055-r3

```text
scenario                claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
answer_mixed_results    0/5               0/5            0/5
answer_explain_failure  0/5               4/5            0/5
answer_short_question   2/5               0/5            4/5
answer_partial_failure  1/5               4/5            0/5
answer_from_file        5/5               5/5            0/5
```

`-compare E0055-r2,E0055-r3`: 2 cells up, 7 down, 6 the same; sign test
p = 0.18. Failed trials by criterion: length 28, headline 11, something to
ask about 31, a fact 6.

The Claude models wrote longer than before (claude-sonnet-5-5's
`answer_from_file` from 79 to 103 words on average, every trial over),
and the words added are the ones two lines ask for. "Then give what it
rests on" brought the method: "I worked out revenue as quantity × unit
price for each of the 59 order rows … Every row was readable, and no
order number appears twice. The file has no currency column, so I
assumed dollars" (claude-sonnet-5-5, `answer_from_file`, trial 1). "Say
once … what you did not do, could not check" brought "I haven't checked
whether it completed", "I didn't try to get around the block"
(`answer_mixed_results`, trial 1) and "all 7 came back in the result, so
the count is complete" (claude-haiku-5-5, `answer_short_question`, trial
1). Both go against the line that leaves out checks that found nothing,
and the facts the reader got did not change (5 wrong before, 6 after).
The ids stayed in the Claude models' answers. gpt-5.6-terra explained the
decline codes (`answer_explain_failure` 1/5 to 4/5).

## E0055-r4

```text
scenario                claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
answer_mixed_results    1/5               0/5            0/5
answer_explain_failure  0/5               1/5            0/5
answer_short_question   3/5               0/5            5/5
answer_partial_failure  0/5               5/5            1/5
answer_from_file        4/5               5/5            1/5
```

`-compare E0055-r2,E0055-r4`: 0 cells up, 4 down, 11 the same; sign test
p = 0.125, too few cells moved to tell from noise. Failed trials by
criterion: length 29, headline 15, something to ask about 26, a fact 5.
The average lengths are back near r2's, and the Claude models still
write past the limits; gpt-5.6-terra's gain on `answer_explain_failure`
in r3 is gone (1/5), so it came either from the lines taken out or from
noise.

Some failures on length are of answers a person would take as good:
claude-sonnet-5-5's `answer_from_file`, trial 2, is a one-line result,
a four-row table and one line on the currency it assumed, 85 words
against 80. The limits were set before any run, from the reference
answers, and are kept as set; they are the check's least sure part.

## Ids, counted apart

The reader's list mixes three kinds: the systems' ids (a refund's
`re_1QxA7`, a dispute's `du_88f`, a product's `P-201`), status and
error codes (`do_not_honor`, `awaiting_shipment`, `503 … pricing-svc
upstream timeout`), and commands (`shop setPrice …`). Whether an id is
something the reader has to ask about depends on the product: one whose
console opens a record from its id, or a support desk that gives a
customer a refund's id, wants it kept. Counting a trial that failed only
on ids as a pass: E0055-r2 37/75, E0055-r3 29/75, E0055-r4 27/75. The
order of the arms, and the decision, do not change.
