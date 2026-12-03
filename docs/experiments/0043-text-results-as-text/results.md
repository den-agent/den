# 0043 A tool's text result printed as text: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0043-r1 | 2026-12-03 | Before: a text result printed as a JSON string | uncommitted, on 398e762, with the MCP bridge and without the change | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^mcp_` (2) | 30/30 |
| E0043-r2 | 2026-12-03 | After: a JSON string result printed as its text | uncommitted, on 398e762 | the same | the same | 30/30 |

Transcripts: `out/E0043-r1/` and `r2/` on the machine that ran them.

## Calls a trial, and trials with a `jq` parse error

| Model | Scenario | Calls before | Calls after |
|---|---|---|---|
| claude-haiku-5-5 | `mcp_text_to_file` | 2.2 | 3.0 |
| claude-haiku-5-5 | `mcp_text_read` | 2.4 | 2.4 |
| gpt-5.6-luna | `mcp_text_to_file` | 2.0 | 2.2 |
| gpt-5.6-luna | `mcp_text_read` | 1.0 | 2.0 |
| gpt-6-luna | `mcp_text_to_file` | 2.0 | 2.0 |
| gpt-6-luna | `mcp_text_read` | 1.0 | 1.6 |

Trials (of 10 a model) in which `jq` failed on a result: before 5, 2
and 0; after 10, 7 and 3 (claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna).
Before, the failures were `jq 'keys'` on a string, which the model
followed with `jq -r .`; after, `jq` on text, which it followed by
running the tool again without `jq`.

gpt-6-luna saved the page with the `write` tool, typing it out, in all
five `mcp_text_to_file` trials of both arms; gpt-5.6-luna did in one
before and four after. The check passed each of them: the text was
typed exactly.

## E0043-r1

```
capability: passes some of the time; measured over several trials
scenario          claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
mcp_text_to_file  5/5               5/5           5/5
mcp_text_read     5/5               5/5           5/5
```

## E0043-r2

```
capability: passes some of the time; measured over several trials
scenario          claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
mcp_text_to_file  5/5               5/5           5/5
mcp_text_read     5/5               5/5           5/5
```
