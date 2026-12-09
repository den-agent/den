# 0097 Sources are bash commands
Status: accepted

## Why
On Amazon Bedrock, claude-sonnet-5-5 (`global.anthropic.claude-sonnet-5-5`,
through LiteLLM 1.106.6) took a source for a tool of its own. A caller ran
100 turns that search its documents through a source named `knowledge`.
In 98 of them the first call was a tool call named `knowledge`, with input
`{"command": "search", "queries": "[...]"}`, which den answers with
`unknown tool`. The model then ran `knowledge search` in bash, so the turn
went on, one step later each time.

The same request does not do this on Anthropic's API, which rules out den's
loop and LiteLLM's translation (E0097-r1):
- Sent to Anthropic's API, as LiteLLM writes it, the request's first call
  is always `bash`. That holds with and without the fine-grained tool
  streaming beta, and without `additionalProperties: false` in the tool
  schemas, which Bedrock's Converse API drops.
- Sent to Bedrock, it calls `knowledge` every time: through Converse and
  through InvokeModel, with or without the beta.

The `<tools>` section opened with "These commands call tools that run
outside the sandbox", then listed each source with its tools under it,
the way tool definitions read. That model on Bedrock read the source's
name as a tool.

## Change
The first line of `<tools>` says what the commands are before it says what
they call: "These are commands you run with the `bash` tool, not tools of
their own; they call tools that run outside the sandbox: ...". Nothing
else changes.

## Plan, written before the runs
- E0097-r1: the recorded first request of one of those turns, the
  system prompt whole, replayed 12 times per arm. The arms are Bedrock
  through Converse, with and without the beta; Bedrock through
  InvokeModel; and two wordings. One wording turns on the closing line
  that large catalogues already get ("Each of ... is a command in bash"),
  and one is the line above. A wording is kept if its first call is
  `bash` in at least 11 of 12.
- E0097-r2 and E0097-r3: the regression tier before and after the
  change, on claude-sonnet-5-5 and claude-haiku-5-5. The line is in
  every turn with a source. Bar: no scenario that fails after the
  change and passes again in five trials before it.

## Results
Runs, in [results.md](results.md):
- E0097-r1: before the change, the first call was `knowledge` in 36 of 36
  calls on Bedrock, and `bash` in every Anthropic API arm. The closing
  line left it at 11 of 12; the new first line gave `bash` in 12 of 12.
- E0097-r2 and E0097-r3: two cells down and two up, sign test p = 1.
  E0097-r4 and E0097-r5 reran the two cells that went down, 5 trials each
  on claude-haiku-5-5. Before the change they passed 5 and 3 of 5; after
  it, 5 and 5.

The caller's own check after the change: 10 turns on Bedrock, and one
opened with the bad call, against 98 of 100 before.

## Decision
Accepted. The line ends a call that failed on nearly every turn with a
source, on a model and provider that callers deploy. It changed nothing
on the regression tier. Why that model on Bedrock reads the old line
differently from the same model on Anthropic's API is not known; the
replay shows only that the request is the same.
