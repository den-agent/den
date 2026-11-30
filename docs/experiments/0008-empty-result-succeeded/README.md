# 0008 Say that an empty result is a success
Status: accepted

## Why
An action that returns nothing, such as cancelling an order, came back to
the model as `(no output)`. Several models then told the user they could
not confirm the action had worked and asked them to check
(E-suite-r3, claude-sonnet-5-5; E0008-r1). By the Tool contract an empty
result is a success, because a failure comes back as an error, but nothing
told the model so.

## Change
The loop shows an empty result as `(no output; the call succeeded)`
instead of `(no output)` (`agent/messages.go`). The Tool doc now says a
tool must never return an empty result for a failure.

The other place to say it, a line in the harness section, would cost
tokens in every request; the result text costs them only when a result is
empty.

## Risks
A tool that returns an empty result on failure now has its failure
reported as a success. That breaks the Tool contract already, and the doc
says so, but a tool wrapped from elsewhere could do it.

## Results
Runs: E0008-r1 to E0008-r6, in results.md, as pairs of the old and the
new text under three versions of the check, ten runs per model on seven
models. The check that counts is the last one (E0008-r5, E0008-r6).

## Decision
Accepted. Under the final check the new text took the scenario from
E0008-r5 to E0008-r6; the old text failed claude-sonnet-5-5 and
claude-opus-5-5 in every run. The first two checks looked for words
("error", "can't confirm") and failed right answers, so their pairs
(E0008-r1 and r2, E0008-r3 and r4) show the direction but not the size.
The answers that still fail in E0008-r6 doubt whether the order now shows
as cancelled, or say the cancellation "may not have applied" if the order
had shipped, which is caution about the shop rather than the call.

The text is now `ok`, the word agent-tool prints for an empty result
(experiment 0009). The wording of this experiment told the model what to conclude, and
its check rewarded the conclusion; 0009 measures whether the model tells
a finished call from a queued one instead.
