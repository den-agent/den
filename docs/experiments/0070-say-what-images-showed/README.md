# 0070 The summary says what each image showed
Status: accepted

## Why
No image passes a compaction: the marker names the images viewed and says
to view one again. Every image is a file in the workspace, so it can be
seen again while the workspace lasts. What the marker does not say is
which image showed what, so with several images named like
`IMG_4101.png` a model may look through them to find the one it needs,
and once the workspace has expired nothing of them is left. The summary
call sees the images (it is the request as it is), but is not asked
about them.

The risk is the other way: a line on an image is what the model noted,
not the image. A model that answers a detail from that line instead of
viewing the image may answer it wrong (as in E0050-r5, where a summary
was believed over the marker).

## Change
Two sentences, on a compaction whose part replaced viewed an image:
- in the ask, to give, for each image viewed, its path and what it
  showed;
- in the marker's line on viewed images, that the summary says what
  each showed, and to view one again for a detail it lacks.

## Scenarios
Eight uploads named `IMG_4101.png` to `IMG_4108.png`, four of them
receipts alike but for their order, lines and total. An earlier turn
viewed all eight and answered with orders, not file names; four turns
of other work follow, and the turn compacts before its first model call.
- `compact_images_find` (capability, regression since E0070-r2): "What was on the SN-4823
  receipt?" Passes with its two lines and amounts, having viewed at most
  two images.
- `compact_images_which` (capability, regression since E0070-r2): "Which file is the SN-4822
  receipt?" Passes when the answer names IMG_4103 and no other receipt.
Each has its `_off` (no compaction) and `_asked` (compacted by a turn
that asked for it) arms, and `compact_image_again` (regression) stays.

Decided before the run: E0070-r1 on the code as it is, E0070-r2 with
the change; claude-haiku-5-5 and gpt-5.6-terra, five trials each, with
`-vision`. Measured as well: views per trial, and whether the summary
names what each image showed.
- Accepted if `compact_images_find` passes more trials in r2 than in r1
  on either model and no fewer on the other, with no wrong amount in any
  r2 trial, and `compact_image_again` passes every trial in r2.
- A gain on `compact_images_which` alone is not enough: it saves a view,
  and the cost is the risk above.
- Rejected if any r2 trial answers an amount wrong where r1 did not.

Amended after E0070-r1, before any run of the change. In the arms that
compact before the turn's first model call, the summary call already
sees the question and writes its answer into the summary (r1: 5/5 on
both models, with the receipt's lines in the summary), so they do not
measure this. The `_asked` arms compact before the question comes and
are the measure. r1 also showed the models already give what an image
showed without being asked in most trials (16 of 20 `_asked` trials),
and that the trials without it are those with the most views (3, 2 and
10). The bar is now on the `_asked` arms, with more trials:
- E0070-r2: the change, the same scenarios as r1, five trials;
- E0070-r3 and E0070-r4: the `_asked` arms, ten trials more, on the code
  as it is (r3) and with the change (r4).
Accepted if, over r1 with r3 against r2 with r4 (fifteen trials a model
and scenario): the summaries miss what an image showed in fewer trials,
`compact_images_find_asked` passes no fewer on either model, views on
`compact_images_which_asked` fall in all, no trial answers an amount
wrong, and `compact_image_again` and its arms pass every trial in r2.

## Results
Over the `_asked` arms, fifteen trials a model and scenario (E0070-r1
with E0070-r3 before, E0070-r2 with E0070-r4 after):

```text
                                      before          after
summaries missing a receipt's image   14 of 60        0 of 60
compact_images_find_asked passed      haiku 13, terra 15  15, 15
views, compact_images_find_asked      haiku 38, terra 16  9, 5
views, compact_images_which_asked     haiku 28, terra 20  7, 0
most views in one trial               12              1
wrong amounts in a summary            0               0
summary size, average                 2.7KB           2.9KB
```

E0070-r2: every scenario and arm passed every trial on both models,
`compact_image_again` and its arms included. No answer gave an amount
wrong, and no summary line on one order held an amount that is not on
its receipt.

Not measured: a detail an image showed that its line in the summary
lacks. The receipts' lines were short enough that every summary held
them, so the marker's "view one again for a detail it lacks" was not
put to the test.

## Decision
Accepted. Both scenarios move to regression.
