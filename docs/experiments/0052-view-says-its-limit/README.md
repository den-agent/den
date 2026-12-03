# 0052 view's description says the size it shows
Status: rejected

## Why
`view` downscales an image to at most 1568 pixels on a side and about
1.15 megapixels (0045), and the model learns it only after a view, from
the result's "shown at". On a tall screenshot whose text is too small
once downscaled, the models looked at parts of it, cut out with a
command and viewed one at a time, but cut parts too large to be shown
whole, or enlarged them, so `view` downscaled them again and the text
stayed small (E-suite-r26, `view_tall_screenshot`: 4/5 and 3/5 on the
gpt models, each failure a misread number).

## Change
`view`'s description says the limit:

    -Show you an image file: PNG, JPEG, GIF or WebP. To see a page of a document, a chart or a slide, make an image of it first. An image stays in the conversation, so view only those you need.
    +Show you an image file: PNG, JPEG, GIF or WebP. One larger than 1568 pixels on a side or 1.15 megapixels is shown downscaled to fit. To see a page of a document, a chart or a slide, make an image of it first. An image stays in the conversation, so view only those you need.

It states the fact only; what to do with it (cut a part no larger than
that) is left to the model.

## Scenarios
- The regression tier with every turn offered `view` (`-vision`), one
  trial on claude-haiku-5-5, gpt-5.6-luna and gpt-6-luna, before
  (E0052-r1) and after (E0052-r2). The description is in every turn of
  a model that sees images.
- The three dense-image scenarios after the change (E0052-r3), five
  trials on the same models, against E-suite-r26 before:
  `view_dense_page`, `view_tall_screenshot`, `view_scanned_table`.

Decided before the runs:
- The change stands if the regression tier passes after as it did
  before, failures the transcripts tie to the change counted, and the
  dense-image scenarios pass as many trials as before or more on every
  model, with the parts the models view no larger than the limit in
  most trials that cut one.

## Risks
- A model cuts every image into small parts it did not need to, viewing
  more images (they stay in the conversation).
- A model reads the number as a reason not to view a large image at all.

## Results
Runs: E0052-r1 and E0052-r2 (the regression tier before and after) and
E0052-r3 (the dense-image scenarios after, against E-suite-r26), in
results.md. Told the limit, the models cut and viewed parts as before.

## Decision
Rejected: the description is back as it was. The regression tier was
unharmed (E0052-r2, no failure tied to the change), but the change did
not do what it was for. Two models passed one dense-image trial fewer
and one two more (E0052-r3), within what five trials tell apart, and
the gpt models kept enlarging the parts they cut, most of them past the
limit they had just been told, the measure decided before the runs.

That measure was the wrong one: an enlarged part shrunk back is still
at the file's resolution or more, and the gpt failures on the
screenshot were a wrong order read at full resolution. So the size
`view` shows was not what failed in those trials, and stating it could
not help. Where it was (a scanned table whose PDF a model rendered at a
low resolution, or cut into header and row apart), the models did not
change what they did either. A way to view a part of an image at the
file's resolution, without a command, is the next thing to measure
(experiment 0053).
