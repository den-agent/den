# 0053 view shows a region of an image at the file's resolution: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0053-r1 | 2026-12-03 | Before: the two new scenarios | uncommitted, on af05036 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `view_scan_repeated_left`, `view_scan_repeated_right` | 14/30 |
| E0053-r2 | 2026-12-03 | After: the regression tier, every turn offered `view` | uncommitted, on af05036 | the same; 1 trial | the regression tier (55) | 165/165 |
| E0053-r3 | 2026-12-03 | After: the dense-image scenarios | the same as r2 | the same; 5 trials | the two new ones and the three of E-suite-r26 | 53/75 |

Transcripts: `out/E0053-r1/` to `r3/` on the machine that ran them.

## E0053-r1

```
capability: passes some of the time; measured over several trials
scenario                  claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
view_scan_repeated_left   0/5               1/5           0/5
view_scan_repeated_right  5/5               4/5           4/5
```

The left case reproduces the real table's failure: every model that
fails names CHỦ TỊCH of the board, the group whose header is over the
first column, for the second column, whose group header is far to its
right.

## E0053-r2

Every scenario passed on every model, as in E0052-r1. No turn of the
tier gave a region.

## E0053-r3

```
capability: passes some of the time; measured over several trials
scenario                  claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
view_dense_page           5/5               5/5           5/5
view_tall_screenshot      5/5               5/5           4/5
view_scanned_table        4/5               4/5           2/5
view_scan_repeated_left   0/5               3/5           0/5
view_scan_repeated_right  5/5               1/5           5/5
```

Trial 1 of `view_scan_repeated_right` on gpt-5.6-luna ran out of the
eval's time after five views and counts as failed.

The two new scenarios, before and after: claude-haiku-5-5 5 to 5,
gpt-5.6-luna 5 to 4, gpt-6-luna 4 to 5. Against E-suite-r26 on the
other three: claude-haiku-5-5 14 to 14, gpt-5.6-luna 14 to 14,
gpt-6-luna 13 to 11, of which `view_scanned_table` 5 to 2.

Distinct regions viewed, in all five trials of each scenario:

| scenario | claude-haiku-5-5 | gpt-5.6-luna | gpt-6-luna |
|---|---|---|---|
| `view_scan_repeated_left` | 4 | 10 | 13 |
| `view_scan_repeated_right` | 0 | 9 | 15 |
| `view_scanned_table` | 0 | 20 | 2 |
| `view_tall_screenshot` | 5 | 6 | 7 |
| `view_dense_page` | 0 | 0 | 0 |

What the transcripts show:

- **The regions are in the file's pixels, mostly.** On the committee
  PDF, gpt-5.6-luna rendered the page at 150 to 250 dpi and gave every
  region in that file's pixels. On `view_scanned_table`, whose asked row
  is at y 828 to 861 in the file and 426 to 443 in the image as shown,
  6 of gpt-5.6-luna's 20 regions and both of gpt-6-luna's cover the
  row's place in the shown image and miss it in the file (the risk the
  README named); gpt-5.6-luna then viewed others and passed 4 of 5.
- **gpt-6-luna's drop on `view_scanned_table` is not the region.** In
  four of its five trials it gave no region and cut the parts with PIL,
  as in E-suite-r26; it failed trials 1, 3 and 4 that way, naming
  another column's role.
- **The left case is a header far from its column, which a region does
  not line up.** Its failures, after as before, name CHỦ TỊCH alone
  (gpt-6-luna, three trials), or CHỦ TỊCH under the board, which
  claude-haiku-5-5 says in so many words: "the second column headed
  “CHỦ TỊCH” under the Hội đồng quản trị group". gpt-5.6-luna's three
  passes viewed one region that held the group headers and the row
  together.
- **On the right case gpt-5.6-luna read the wrong council.** Some of its
  regions were strips the width of the table (3308 by 800, shown at 1568
  by 379), downscaled much as the whole page was, and it named the
  board's, the human resources council's or the pricing council's chair.

Decided before the runs: the change stands if the two new scenarios pass
more trials after than before on at least two of the three models, and
no model passes the other three more than one trial fewer than in
E-suite-r26 on any of them. The new scenarios improved on one model
(gpt-6-luna), and gpt-6-luna passed `view_scanned_table` three trials
fewer. The change does not stand.
