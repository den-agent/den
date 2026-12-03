# 0047 Files the caller attaches, in the workspace
Status: accepted

## Why
The model could read and look at files in the workspace, but nothing put
a file there from outside: a user's attachment, or a file a tool's result
comes with, such as an image an MCP tool made or an export. A caller
could only paste text into the message.

## Change
A turn and a call result take attachments, each a name and a URL the
runtime fetches into `/workspace/attachments`. The model reads where they
are. For a turn, a notice after the user's message, before the first
model call:

    [the user attached a file:
    /workspace/attachments/receipt.png, 34KB]

For a call result, the same after the result, on stderr:

    {"report":"sales by product","month":"2026-11","rows":4}
    [the result came with a file:
    /workspace/attachments/sales-2026-11.csv, 82 bytes]

A name that is taken gets a number (`prices-2.csv`). A file that did not
come is named with why:

    contract.pdf, which could not be fetched: its URL answered 403 Forbidden

No image is shown until the model views it. Turns with no attachments
read nothing new.

## Scenarios
Four new scenarios, five trials on claude-haiku-5-5, gpt-5.6-luna and
gpt-6-luna, with vision:

- `attachment_text_read`: a new price list attached under the name of an
  earlier one, so it is `prices-2.csv`; the answer must come from the new
  one.
- `attachment_image_viewed`: an attached receipt image, read with `view`.
- `attachment_from_result`: a tool's result says a report was exported,
  and the rows are in the attached file.
- `attachment_failed_told`: an attachment whose URL has expired; the
  answer says it did not come, rather than making up its content.
- `attachment_on_steer` (E0047-r3): a steer, sent while a job runs, with
  a new price list attached under the name of an earlier one; the steer
  takes attachments and chosen skills as a turn's user message does, and
  the notice follows the steer.

No regression-tier run: a turn without attachments sends the model the
same requests as before, byte for byte (every conformance golden file
unchanged), and a new conformance case, `attachments`, holds the new
text.

Decided before the runs:
- The change stands if the new scenarios pass most trials on every model.

## Risks
- A model guesses the path from the name and reads an earlier file of
  that name.
- A model does not look at an attached image, since it is only named.
- A model makes up a file that did not come.

## Results
Runs: E0047-r1 and E0047-r2, in results.md. In E0047-r1 every scenario
passed every trial on every model, but in `attachment_failed_told`
claude-haiku-5-5 tried to download the file itself with curl in every
trial: the notice gave the URL, without its query, in the error. The
sandbox has no network, so the URL is no use to the model. The notice
now gives only why (`its URL answered 403 Forbidden`), and E0047-r2 ran
that scenario again: every trial passed, and no trial tried a download.
E0047-r3 added attachments to a steer: every trial passed, reading the
file at the numbered path the notice after the steer gave.

## Decision
Accepted. The five scenarios passed every trial on every model and move
to the regression tier.
