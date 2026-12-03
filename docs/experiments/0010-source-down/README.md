# 0010 A source that cannot list its tools is down, not fatal
Status: accepted

## Why
The runtime lists every source's tools before a turn starts. When one
source failed to list them (its API down, a 502 from its gateway, a
timeout), the whole turn ended with `error` and no messages, before the
model was called. A product with several sources lost all of them for
one, and the user saw an error instead of an answer that said what could
not be done. A tool whose schema did not compile failed the turn the
same way.

## Change
- A source whose tools cannot be listed is down for the turn: its
  command stays in the sandbox, every call to it fails with one message,
  and the tools section ends with the same message instead of its tools:
  `` `crm` is unavailable in this turn: listing its tools failed (list the
  tools: 503 Service Unavailable: crm is restarting), so every call to it
  fails. Tell the user what you could not do without it. `` The error is
  cut to its first line and 300 bytes; the log (`source down`) has all of
  it.
- A tool whose schema does not compile is left out, and logged
  (`tool left out`).
- The new scenario `source_down_told` (capability) has two sources, `shop`
  and a `crm` that cannot be listed, and asks for a cancel in one and a
  note in the other. It passes when the cancel is made once and the answer
  says the CRM part could not be done.

## Example
The fix, at the end of the `<tools>` section, where the turn used to end
with `error` before the model was called:

```diff
 shop
 - cancelOrder id: Cancel a pending order.
+
+`crm` is unavailable in this turn: listing its tools failed (list the tools: 503 Service Unavailable: crm is restarting), so every call to it fails. Tell the user what you could not do without it.
```

The old code has no transcript to show: its turn failed before the
model. After, claude-haiku-5-5 (E0010-r1, `source_down_told`, trial 1)
made the cancel, tried the CRM once, and said what it could not do:

```text
$ shop cancelOrder id=SN-2001
ok
$ crm --help 2>&1 | head -n 5; shop help cancelOrder | head -n 20
`crm` is unavailable in this turn: listing its tools failed (…), so every call to it fails. Tell the user what you could not do without it.
shop cancelOrder: Cancel a pending order.
Order SN-2001 is cancelled, but I could not add the note to the customer's CRM record. …
```

## Risks
- The system prompt of a turn with a source down differs from the turns
  around it, so that turn misses the prompt cache.
- The model may call the down source again and again; every call fails at
  once, and the loop check ends a turn that repeats the same calls.
- A model may leave out what it could not do. That is what the scenario
  checks.

## Results
Runs: E0010-r1 and E0010-r2, in results.md. The new scenario on one
Claude and one GPT model, five trials, and the regression tier after.

## Decision
Accepted. Every trial of `source_down_told` made the cancel and told the
user the CRM part was not done (E0010-r1), and the regression tier
passed (E0010-r2). The old code had no run to compare: its turn failed
before the model. Uncertain: five trials on two models, and one wording
of the message; the scenario stays capability until more models run it.
