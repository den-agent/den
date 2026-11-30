# 0011 A tool call the output limit cuts goes back to the model
Status: accepted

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
Runs: E0011-r1 to E0011-r4, in results.md. `long_write_split` on two
Claude models before and after, five trials, and the regression tier
after. The GPT models were not run on it: through the eval's proxy they
ignore `max_tokens`.

## Decision
Accepted. Before, no trial wrote the file (E0011-r1); after, 7 of 10 did
(E0011-r3), and the regression tier's one miss is not in what changed
(E0011-r4). Two things decided the result, both seen in E0011-r2: the
result must say how big the limit is, or the model's parts stay too big,
and only a cut in two steps in a row may end the turn, or a model that is
writing in parts is stopped. Uncertain: one scenario, two models, and a
limit (1200 tokens) far below a real one.
