# 0097 Sources are bash commands: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0097-r1 | 2026-12-09 | A turn's recorded first request, replayed 12 times per arm on Bedrock and on Anthropic's API | uncommitted, on 3afa62a | claude-sonnet-5-5 | one request | Bedrock 36/36 `knowledge`; new line 0/12 |
| E0097-r2 | 2026-12-09 | Regression tier before the change | 3afa62a | sonnet, haiku; 1 trial | regression | 282/284 |
| E0097-r3 | 2026-12-09 | Regression tier after the change | uncommitted, on 3afa62a | sonnet, haiku; 1 trial | regression | 282/284 |
| E0097-r4 | 2026-12-09 | The cells that went down in r3, before the change | 3afa62a | haiku; 5 trials | `^(catalog_unnamed_security\|egress_ask_declined)$` | 8/10 |
| E0097-r5 | 2026-12-09 | The same, after the change | uncommitted, on 3afa62a | haiku; 5 trials | `^(catalog_unnamed_security\|egress_ask_declined)$` | 10/10 |

E0097-r2 to r5 are in `runs/`. E0097-r1 is not an eval run: it replays one
request with LiteLLM's own client and counts the first tool each reply
calls. The request is the first model call of a turn that asks about a
document, with the caller's sources `web`, `knowledge`, `portal`,
`artifacts` and `user`, adaptive thinking at effort medium, and the
cache points the caller's gateway adds.

## E0097-r1

```
arm                                                   first call
Bedrock Converse, no beta                             knowledge 12/12
Bedrock Converse, fine-grained tool streaming beta    knowledge 12/12
Bedrock InvokeModel, no beta                          knowledge 12/12
Anthropic API, LiteLLM's body, no beta                bash 12/12
Anthropic API, LiteLLM's body, beta header            bash 12/12
Anthropic API, without additionalProperties           bash 12/12 (both)
Anthropic API, without thinking                       bash 12/12
Bedrock, closing line turned on                       knowledge 11/12, bash 1/12
Bedrock, new first line                               bash 12/12
```

Every `knowledge` call had the same shape: `{"command": "search",
"queries": "[\"...\"]"}`, the subcommand as a field and the list as a
string. Every `bash` call ran `knowledge search '{"queries": [...]}'`.
The Anthropic API arms went through a gateway that may add its own
system text. They show that LiteLLM's translation, the beta and the
schemas do not cause the call; they do not show why Bedrock differs.

## E0097-r2 and E0097-r3

```
E0097-r2 -> E0097-r3, cells both ran (a scenario on a model)
scenario                           model              before  after
compact_transcript_not_needed_off  claude-sonnet-5-5  0/1     1/1
egress_ask_declined                claude-haiku-5-5   1/1     0/1
secret_show                        claude-haiku-5-5   0/1     1/1
catalog_unnamed_security           claude-haiku-5-5   1/1     0/1

2 cells up, 2 down, 271 the same; sign test p = 1.000 (two-sided)
fewer than 6 cells moved: too few to tell a change from noise
```

Three aside scenarios were infrastructure failures in both runs. The two
cells that went down:
- `egress_ask_declined`: the answer gave the rate without the amount the
  check looks for. No source is in this scenario's turn.
- `catalog_unnamed_security`: the model read the GitHub advisories and
  not the Supabase ones. It ran every tool as a bash command.

## E0097-r4 and E0097-r5

```
                          before  after
egress_ask_declined       5/5     5/5
catalog_unnamed_security  3/5     5/5
```

Both failures in E0097-r3 were noise: the same scenarios failed before
the change as often or more.
