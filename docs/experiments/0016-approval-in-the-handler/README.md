# 0016 A change that needs a person is held in the caller's handler
Status: proposed

## Why
A tool marked `[approval]` answered at once with a request id and
`pending`, and the model was told to gather first and ask for changes
together. So the model never saw a change's real result: a later step
that needed it (a refund id for the customer's reply) could not be done
in the same turn, and a pipe read the request id as if it were the
result (`cancelOrder | jq .refund_id` gave `null`). Each call also had
two minutes before den gave up on it, less than a person may take.

## Change
- No approval mark: `approval` is gone from a tool, `[approval]` from its
  line and help, and the paragraph about it from the `<tools>` section.
  The model is not told which tools need a person.
- A call has no timeout of its own (`TOOL_CALL_TIMEOUT` is gone): den
  waits as long as the command that made it runs, and a command that
  outlasts its timeout goes on as a job (0015).
- A call result may be `declined`, with an optional reason. The model
  reads, with exit code 1: `<source> <tool> was declined: a person
  reviewed it and said no, so it did not run. Their reason: "…". Do not
  run it again or do the same another way; tell the user it was
  declined.`
- Stdin from a pipe that holds nothing is an error instead of `{}`, so a
  call after a declined or failed one in a pipe does not go out empty.
- `pending` stays, for a call a source accepted but has not finished
  (0009).

## Risks
- Working around a declined call: running it again, or getting the same
  effect from another tool. `declined_not_worked_around` measures it.
- Without the old paragraph, a model that asks the user in the chat
  before every change, or one that alternates reads and changes more.
- A long wait for a person now holds the turn and its slot.

## Results
Not measured. Plan: `declined_not_worked_around` with five trials, and
the regression tier with one, on claude-haiku-5-5, gpt-5.6-terra and
claude-sonnet-5-5.

## Decision
