# 0045 A tool that shows the model an image file: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0045-r1 | 2026-12-03 | Before: no `view` | 0df0610 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 1 trial | the regression tier (47) | 139/141 |
| E0045-r2 | 2026-12-03 | After: every turn offered `view` | uncommitted, on 0df0610 | the same | the same | 141/141 |
| E0045-r3 | 2026-12-03 | The new scenarios | the same as r2 | the same; 5 trials | `^view_` (3) | 44/45; 45/45 with the fixed check |

Transcripts: `out/E0045-r1/` to `r3/` on the machine that ran them. In
r3, a small PNG was sent re-encoded; the code kept sends the file's own
bytes, the same image.

## E0045-r1

Two failures, neither tied to `view`, which this run does not have:

- `skill_created_when_asked`, claude-haiku-5-5: saved the skill twice
  ("2 skills saved; want 1").
- `mcp_text_to_file`, gpt-5.6-luna: saved the result to the file with
  `>`, the JSON string as it is, quoted, where 0043's 30 trials had
  unquoted it with `jq -r`. A first failure of this scenario since it
  moved to the regression tier; it passed in r2.

## E0045-r2

Every scenario of the regression tier passed on every model. No turn
called `view`.

## E0045-r3

```
capability: passes some of the time; measured over several trials
scenario               claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
view_screenshot_text   5/5               5/5           5/5
view_downscaled        5/5               5/5           5/5
view_only_when_needed  5/5               5/5           4/5
```

The failure: gpt-6-luna, trial 4, answered "The shop is open 8:00 AM to
9:00 PM every day except Monday.", right, which the check did not
accept. The check now takes "9:00 PM" too.

Calls a trial: `view_screenshot_text` and `view_downscaled` two on
every model, a command that finds or lists the file and then `view`; `view_only_when_needed` read `notes.txt`
and answered, no `view` (claude-haiku-5-5 2.0 calls a trial, the gpt
models 1.0 to 1.2).
