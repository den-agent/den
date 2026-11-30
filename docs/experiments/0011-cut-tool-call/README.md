# 0011 A tool call the output limit cuts goes back to the model
Status: proposed

## Why
When the output token limit cut a reply in the middle of a tool call (a
`write` of a long file, a long heredoc), `openai` returned an error and
the turn failed, with the steps before it kept. Nothing told the model,
and the user saw an error for a task the model could do in parts.

## Change
- `openai` returns the cut reply, `Truncated` and its tool calls, instead
  of an error.
- The loop runs the calls that are whole. The last one, whose input is
  not a whole JSON object, is not run: its input is stored as `{}`,
  because what was cut is not JSON and a provider would refuse every later
  request that carries it, and its result is `[not run: your reply hit the
  output token limit (1200 tokens for a whole reply) in the middle of this
  call, after 31KB of input, so the input was cut off and dropped. Make
  the call smaller: split what it writes over several calls, each well
  under the limit.]`, or `before any of its input came through` for a
  gateway that sends none. The loop goes on.
- A cut call in two steps in a row ends the turn with `stop: length`:
  each one costs a whole reply of output. A step in between with no cut
  call is progress, and starts the count again.
- The scenario `long_write_split` (capability) asks for about 8KB of
  random words copied into a file, with `max_tokens` 1200.

## Risks
- The model sees none of what it wrote, so it starts the call again.
- A model that cuts twice ends the turn where one more try would work.

## Results
Runs: E0011-r1, in results.md: the old code only. The proxy the eval uses
cannot measure the new code: for Claude it drops a tool call the limit
cut and sends an empty reply with `finish_reason: length`, and the GPT
models ignore `max_tokens`. The change is tested without a model
(`agent.TestCutCall`, `openai.TestRetryAndErrors`).

## Decision
