# 0045 A tool that shows the model an image file
Status: accepted

## Why
A model in the sandbox reads files with commands. That covers the text in
a document, a spreadsheet or a PDF, which a command takes out, but not a
screenshot, a scan or a chart: those are pixels. A model that sees images
had no way to look at one.

## Change
A new sandbox tool, `view`, offered only to a model that sees images. It
takes an image file's path, downscales the image to at most 1568 pixels
on the long side and about 1.15 megapixels, and returns a line with the
result:

    [viewed /workspace/stock.png: 2400x900, shown at 1568x588]

and the image after it. Its description:

    Show you an image file: PNG, JPEG, GIF or WebP. To see a page of a document, a chart or a slide, make an image of it first. An image stays in the conversation, so view only those you need.

The harness section's first line names it with the others:

    -You work in a Linux sandbox through 3 tools: bash, write and edit.
    +You work in a Linux sandbox through 4 tools: bash, write, edit and view.

## Scenarios
- The regression tier, 47 scenarios, one trial each on claude-haiku-5-5,
  gpt-5.6-luna and gpt-6-luna: before (E0045-r1, the code before the
  change) and after, with every turn offered `view` (E0045-r2). The risk
  is in every turn: a fourth tool, and its line in the harness section.
- Three new scenarios, five trials on the same models (E0045-r3):
  `view_screenshot_text` (the text in a small image), `view_downscaled`
  (an image wider than a model is shown, read once downscaled) and
  `view_only_when_needed` (an image in the workspace that the task does
  not need is not viewed).

Decided before the runs:
- The change stands if the regression tier passes after as it did
  before, failures the transcripts tie to the change counted, and the
  new scenarios pass most trials on every model.

## Risks
- A model views images it does not need, each one kept in the
  conversation: more tokens on every later call.
- A model reaches for `view` where a command would take the text out.

## Results
Runs: E0045-r1 (before), E0045-r2 (after) and E0045-r3 (the new
scenarios), in results.md. The regression tier passed 141 of 141 after
and 139 of 141 before; neither failure before involves the change. No turn of the
regression tier called `view`. The new scenarios passed 44 of 45; the one
failure was the check's, which wanted "21:00" or "9 pm" where the answer
said "9:00 PM". With the check fixed the run is 45/45, and no trial of
`view_only_when_needed` viewed the image. `view_downscaled` read a 2400
pixel image shown at 1568 in every trial. The image scenarios took two
calls a trial: one to find or list the file, then `view`.

## Decision
Accepted. The three new scenarios passed every trial on every model,
`view_only_when_needed` once rescored, and move to the regression tier.
