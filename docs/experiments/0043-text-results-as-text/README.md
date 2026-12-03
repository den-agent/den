# 0043 A tool's text result printed as text
Status: rejected

## Why
An MCP server's tools mostly return text, not JSON: a page, a ticket's
thread, a log. den's results are JSON, so the client gives such a result
as a JSON string, and agent-tool prints it as one, quoted, with `\n` for
each line break:

    "# Returns\n\nCustomers may return an item within the window ..."

A model that saves the text to a file or reads a table in it has to
unquote it first (`jq -r .`).

## Change
agent-tool prints a result that is a JSON string as its text, and a
background call's notice does the same; any other result is printed as
its JSON, as before.

## Scenarios
Two new ones, through the MCP bridge (`client/mcpsource`) and an
in-memory MCP server whose `page` tool returns a Markdown page with a
table: `mcp_text_to_file` (save the page to a file exactly) and
`mcp_text_read` (answer from a row of its table). Five trials on
claude-haiku-5-5, gpt-5.6-luna and gpt-6-luna, before (E0043-r1) and
after (E0043-r2).

Decided before the runs:
- The change stands if it passes at least as many trials as before and
  costs no more calls a trial; otherwise it is rejected, since what it
  buys is fewer steps.

## Risks
- agent-tool's stdout is no longer always JSON: a model that pipes a
  result to `jq`, as the tool list and the results teach it to, gets a
  parse error on text.

## Results
Runs: E0043-r1 (before) and E0043-r2 (after), in results.md. Both arms
passed every trial. After, the calls went up where the risk said: the
models piped the result to `jq` first, as they do with every tool, got a
parse error on the text, and ran the tool again without it
(gpt-5.6-luna on `mcp_text_read`: 1.0 call a trial before, 2.0 after).
Before, the same pipe worked: `jq -r .` turned the string into the text,
and `> file` saved it exactly.

## Decision
Rejected, by the rule decided before the runs: no trial gained, and more
calls. A text result stays a JSON string, and stdout stays JSON. Both
scenarios passed every trial on every model before the change, which is
the code kept, and move to the regression tier.
