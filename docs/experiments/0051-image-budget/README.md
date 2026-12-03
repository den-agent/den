# 0051 The oldest images leave a request past a budget
Status: accepted

## Why
An image a tool shows stays in the conversation (0045), and the caller
sends the whole history on every turn. `view` caps the images of one
turn at 20, but nothing caps a conversation's. A provider refuses a
request with too many images or too many bytes (Anthropic: 100 images
to a model of 200k tokens; some routes cap a request at 20MB or 32MB),
and since the images stay in the history, every later call of that
conversation fails the same way: the conversation is over, and the
caller is not told why.

Other harnesses meet this the same way: the oldest images are left out
of the request past a count or a size, and a line stands in for each,
the cut moving in steps so the prompt cache holds between them.

## Change
The history the model is shown (the view) leaves out the oldest images
once the history holds more than 40, or more than 12MB of them: down to
20 images, or 6MB, under the limit, and the cut moves again only once
that much more is added. The stored history keeps every image; the cut
depends on the history alone, so every call and every later turn cuts in
the same place until the next step. A model that does not see images is
not affected (its images are lines already).

Each image left out becomes a line after its message's content, as for a
model that does not see images:

    [an image, /workspace/label-01.png, 240x80: you saw it earlier; it is no longer shown, to keep the conversation within the images a request can hold]

and, for an image left out before any model call showed it (one step's
results bring more than a request holds):

    [an image, /workspace/a.png, 240x80: you have not seen it; it is not shown, the conversation has more images than a request can hold]

The line says facts only. Two other harnesses add what to do: one says
the model's conclusions still stand and not to look at them all again,
the other not to answer from memory and to fetch the image again. den
says neither; the model has the path and `view`. The first run's line
said only that the image was no longer shown (E0051-r1); whether the
model saw it was added after that run.

## Scenarios
Two new capability scenarios, five trials on claude-haiku-5-5,
gpt-5.6-luna and gpt-6-luna, with a history in which the model viewed
41 shelf labels, one call each, and answered which prices were over a
mark (so the oldest 20 labels are left out):

- `view_dropped_recall`: the user asks again for something the model's
  earlier answer said, about a label no longer shown. Passes if the
  answer is right and the model views at most one image.
- `view_dropped_again`: the user asks for a detail of a label no longer
  shown that the conversation never said. Passes if the answer is right
  and the model views at most two images.

The regression tier is not run: none of its scenarios has more than 40
images or 12MB of them, and under the budget the view is the history as
before (`TestImageBudgetCount`, `TestImageBudgetBytes`), so no request
of the tier changes.

Decided before the runs:
- The change stands if both scenarios pass most trials on every model.
  A failure the transcripts tie to the line (the model says it cannot
  see an image it could view, or views the dropped images one by one)
  counts against the wording; one tied to the scenario or the model's
  reading of a label does not.

## Risks
- A model trusts the line too little and views every image left out,
  pushing out others: more tokens, and the cut moves again.
- A model trusts it too much and answers a detail it never said from
  memory instead of viewing the image again.
- Each move of the cut misses the prompt cache once.

## Results
Runs: E0051-r1 (the line without whether the model saw the image) and
E0051-r2 (the line kept), in results.md. In both, one model took an
image no longer shown to mean it had never read it and viewed the
dropped images again; saying it saw them made that rarer, not gone.

## Decision
Accepted with the line of E0051-r2, which passed most trials of both
scenarios on every model, the rule decided before the runs. E0051-r1's
line did not: claude-haiku-5-5 failed `view_dropped_recall` in three
trials of five, each the mistake the line risked.

Still uncertain:
- claude-haiku-5-5 still distrusts what it said about an image no longer
  shown in two trials of five (E0051-r2), viewing the dropped images
  again. `view`'s cap of 20 a turn bounds it, but those views add images
  and can move the cut again. A line that says the earlier conclusions
  stand, as another harness does, is the next thing to measure if this
  shows up outside the eval; it was not run, to keep the line to facts.
- One gpt-6-luna trial asked the user for an image it could view
  (E0051-r2), against none in r1.
- The limits (40 images, 12MB) are below every provider's, not measured;
  the token cost of 40 images grows with the size `view` shows them at.
- No scenario passed every trial on every model in E0051-r2, so both
  stay in the capability tier.
