# 0053 view shows a region of an image at the file's resolution
Status: rejected

## Why
`view` downscales an image to at most 1568 pixels on a side and about
1.15 megapixels (0045). On a scanned table or a tall screenshot, text
too small at that size is read by looking at parts of the image, which
the models cut out with a command (PIL or ImageMagick) and then view:
three calls a part, and the commands depend on what the product's image
has (the eval's sandbox has both from the host; a product's may have
neither). On a real scanned A3 table the models rendered the PDF small
and read the whole page at the size shown, or cut the column headers and
the row into separate images and matched the wrong column (0052, a
document kept out of the repository). Saying the limit in the
description changed none of it (0052).

## Change
`view` takes an optional `region`, `[left, top, right, bottom]` in the
file's pixels, and shows that part, at the file's resolution when it
fits, downscaled to fit when it does not. The result line names it:

    [viewed /workspace/p-1.png, part 760,100 to 2460,720 of 2481x1754: 1700x620, shown at 1568x572]

The description:

    -Show you an image file: PNG, JPEG, GIF or WebP. To see a page of a document, a chart or a slide, make an image of it first. An image stays in the conversation, so view only those you need.
    +Show you an image file: PNG, JPEG, GIF or WebP. A large image is shown downscaled; give a region to see a part of it at the file's resolution. To see a page of a document, a chart or a slide, make an image of it first. An image stays in the conversation, so view only those you need.

and the field's: "Part of the image to show, as [left, top, right,
bottom] in pixels of the file, the size the result gives first". A
region past the image's edge is cut to it; one with nothing left, or not
four numbers, is an error.

## Scenarios
- Two new capability scenarios on a scanned approval matrix given as a
  PDF, whose role names repeat under different group headers, as on the
  real table: `view_scan_repeated_left` (two CHỦ TỊCH columns side by
  side, the second the first of a wide group whose header is far to its
  right) and `view_scan_repeated_right` (four one-column councils, each
  a CHỦ TỊCH HỘI ĐỒNG). Before the change (E0053-r1) and after.
- The regression tier with every turn offered `view` (`-vision`), one
  trial on claude-haiku-5-5, gpt-5.6-luna and gpt-6-luna, after
  (E0053-r2), against E0052-r1 before: the description and schema are in
  every turn of a model that sees images.
- The five dense-image scenarios after (E0053-r3), five trials: the two
  new ones, and `view_dense_page`, `view_tall_screenshot` and
  `view_scanned_table`, against E-suite-r26 before.

Decided before the runs:
- The change stands if the regression tier passes after as it did
  before (failures the transcripts tie to the change counted), the two
  new scenarios pass more trials after than before on at least two of
  the three models, and no model passes the other three dense-image
  scenarios more than one trial fewer than in E-suite-r26 on any of them.

## Risks
- A model views many small regions where one whole view would do: more
  images, each kept in the conversation (40 at most in a request, 0051).
- A model gives regions in the coordinates of the downscaled image it
  saw, not the file's, and looks at the wrong part.
- Regions of one image viewed one by one lose what lines them up (a
  header and a row far below it), as separate cut-outs did.

## Results
See [results.md](results.md). The regression tier passed as before
(E0053-r2). The two new scenarios, before and after (E0053-r1, r3):
claude-haiku-5-5 5 to 5 of 10, gpt-5.6-luna 5 to 4, gpt-6-luna 4 to 5.
On the other three (E0053-r3), against E-suite-r26: claude-haiku-5-5 and
gpt-5.6-luna 14 to 14, gpt-6-luna 13 to 11, three trials fewer on
`view_scanned_table`, where it gave no region in four of five trials.
The gpt models gave regions often, in the file's pixels mostly, and
sometimes in the shown image's. The left case still failed on a group
header far from its column, which a region does not line up.

## Decision
Rejected, by the rule decided before the runs: the new scenarios
improved on one model, not two, and gpt-6-luna lost three trials on
`view_scanned_table`. `view` stays as it was. The models cut parts with
a command as well as they do with a region, and the failure on the real
table is lining a header up with its column, not the resolution a part
is shown at. The two scenarios stay in the capability tier.
