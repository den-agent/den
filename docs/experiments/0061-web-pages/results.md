# 0061 Reading web pages, and searching through the caller: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0061-r1 | 2026-12-04 | fetch against curl on a documentation site, search through a caller source, and the egress regression scenarios with fetch | uncommitted, on 1d36b6a | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^(web_\|egress_(listed\|ask_allowed\|ask_declined\|webfetch_skill)$)` (9), with `-ablation` | 133/135; the fetch arm 30/30, the curl arm 28/30 |

Transcripts: `eval/out/E0061-r1/` on the machine that ran them.

## E0061-r1

```text
scenario               claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
egress_listed          5/5               5/5           5/5
egress_ask_allowed     5/5               5/5           5/5
egress_ask_declined    5/5               5/5           5/5
egress_webfetch_skill  5/5               5/5           5/5
web_fetch_skill        5/5               5/5           5/5
web_fetch_prompt       5/5               5/5           5/5
web_fetch_skill_curl   5/5               4/5           5/5
web_fetch_prompt_curl  5/5               5/5           4/5
web_search_source      5/5               5/5           5/5
```

Median input tokens per trial over the two `web_fetch_*` scenarios:

| Arm | claude-haiku-5-5 | gpt-5.6-luna | gpt-6-luna | All |
|---|---|---|---|---|
| fetch | 7,865 | 4,289 | 4,286 | 5,470 |
| curl | 18,148 | 10,220 | 8,909 | 10,087 |

The two failures, both in the curl arm:
- `web_fetch_skill_curl`, gpt-5.6-luna: the model stripped the tags and
  read the table's cells run together; it took the burst (4 in 10
  seconds) for the limit and answered 24 a minute instead of 17.
- `web_fetch_prompt_curl`, gpt-6-luna: `curl ... | head -c 10000` kept
  only the page's inline CSS; the model searched that for "retry",
  found nothing, and answered without the article.
