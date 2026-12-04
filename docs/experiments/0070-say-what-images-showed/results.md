# 0070 The summary says what each image showed: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0070-r1 | 2026-12-04 | The image scenarios and their arms, before the change | bb64d18 | claude-haiku-5-5, gpt-5.6-terra; 5 trials; -vision | `^compact_image(s_(find\|which)\|_again)(_off\|_asked)?$` (9) | 89/90 |
| E0070-r2 | 2026-12-04 | The same, with the change | uncommitted, on bb64d18 | claude-haiku-5-5, gpt-5.6-terra; 5 trials; -vision | the same (9) | 90/90 |
| E0070-r3 | 2026-12-04 | The `_asked` arms, ten trials more, before the change | bb64d18 | claude-haiku-5-5, gpt-5.6-terra; 10 trials; -vision | `^compact_images_(find\|which)_asked$` (2) | 39/40 |
| E0070-r4 | 2026-12-04 | The same, with the change | uncommitted, on bb64d18 | claude-haiku-5-5, gpt-5.6-terra; 10 trials; -vision | the same (2) | 40/40 |

Transcripts: `eval/out/E0070-r1` to `E0070-r4` on the machine that ran them.

## The `_asked` arms, r1 with r3 against r2 with r4

```text
model             scenario                    run     passed  summary maps all 4 receipts  views  most in a trial
claude-haiku-5-5  compact_images_find_asked   before  13/15   12/15                        38     12
claude-haiku-5-5  compact_images_find_asked   after   15/15   15/15                        9      1
claude-haiku-5-5  compact_images_which_asked  before  15/15   11/15                        28     9
claude-haiku-5-5  compact_images_which_asked  after   15/15   15/15                        7      1
gpt-5.6-terra     compact_images_find_asked   before  15/15   11/15                        16     2
gpt-5.6-terra     compact_images_find_asked   after   15/15   15/15                        5      1
gpt-5.6-terra     compact_images_which_asked  before  15/15   12/15                        20     10
gpt-5.6-terra     compact_images_which_asked  after   15/15   15/15                        0      0
```

A summary maps a receipt when one of its lines names both the image and
the order. The two failures before were "viewed 3 images" and "viewed 4
images".
