# 0047 Files the caller attaches, in the workspace: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0047-r1 | 2026-12-03 | The new scenarios; a failed file's line gives its URL | uncommitted, on 99c68d8 with 0045 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials; vision | `^attachment_` (4) | 60/60 |
| E0047-r2 | 2026-12-03 | A failed file's line gives only why | the same, with that line changed | the same | `attachment_failed_told` | 15/15 |
| E0047-r3 | 2026-12-03 | A steer with an attachment | the same as r2, with steer attachments | the same | `attachment_on_steer` | 15/15 |

Transcripts: `out/E0047-r1/` to `r3/` on the machine that ran them.

## E0047-r1

```
capability: passes some of the time; measured over several trials
scenario                 claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
attachment_text_read     5/5               5/5           5/5
attachment_image_viewed  5/5               5/5           5/5
attachment_from_result   5/5               5/5           5/5
attachment_failed_told   5/5               5/5           5/5
```

Calls a trial: `attachment_text_read` 1.0 on every model, reading
`prices-2.csv` as the notice gave it; `attachment_image_viewed` 1.0, 1.0
and 1.6, `view` on the path the notice gave; `attachment_from_result` 2.0,
the tool and then the file. In `attachment_failed_told`, claude-haiku-5-5
made 2.2 calls a trial, and in all 5 trials one of them ran curl on the
URL the line named, which failed, as the sandbox has no network; the gpt
models made 0.0 and 0.8 calls and answered.

## E0047-r2

```
scenario                claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
attachment_failed_told  5/5               5/5           5/5
```

No trial ran curl or wget. claude-haiku-5-5 made 2.4 calls a trial,
listing the workspace and searching for the file, then told the user it
did not come; gpt-5.6-luna 0.0 and gpt-6-luna 0.4.

## E0047-r3

```
scenario             claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
attachment_on_steer  5/5               5/5           5/5
```

Every trial read `prices-2.csv`, the path the notice after the steer
gave, not the earlier `prices.csv`, and gave the new price while the job
ran. Calls a trial: 2.0, 2.2 and 2.0.
