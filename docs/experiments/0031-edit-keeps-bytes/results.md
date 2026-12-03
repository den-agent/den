# 0031 Edit says it keeps the rest of the file: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0031-r1 | 2026-12-03 | Before | uncommitted, on 9d7455b (with 0024 to 0030) | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 10 trials | the five edit scenarios | 131/131 (+19 infra) |
| E0031-r2 | 2026-12-03 | After: "Lines you do not change are kept byte for byte." at the end of edit's description | the same, plus the sentence | the same | the same | 130/132 (+18 infra) |
| E0031-r3 | 2026-12-03 | Before, on gpt-5.6-luna | the same as E0031-r1 | gpt-5.6-luna; 10 trials | the five edit scenarios | 49/50 |
| E0031-r4 | 2026-12-03 | After, on gpt-5.6-luna | the same as E0031-r2 | the same | the same | 50/50 |

Transcripts: `eval/out/E0031-r1/` to `r4/` on the machine that ran them.

claude-haiku-5-5 and claude-sonnet-5-5 passed every trial in both arms.
gpt-5.6-terra's upstream was overloaded and then out of quota (`503
server_is_overloaded`): about half its trials in each arm did not run,
the very arm the rule was decided on, so the runs decide nothing. Of
its trials that ran, r2 failed two, both with scripts that rewrote the
file (a Python read and write of `deploy.sh`, one of `server.ini`).

claude-haiku-5-5 used the edit tool less on `edit_crlf` after (3 of 10
against 7 of 10), and its scripts were right: the sentence did not draw
it to the tool.

## E0031-r3 and E0031-r4

gpt-5.6-luna, which has quota, in place of gpt-5.6-terra, by the rule
carried over before the runs. Before, it passed every trial of
`edit_crlf` and `edit_quoted_block`; its one failure was
`edit_rename_across_files`, a plain `str.replace` that also renamed a
longer name, the mistake the rename line in `<harness>` is about. After,
every trial passed. It used the edit tool on `edit_crlf` less after
(five of ten against eight), as claude-haiku-5-5 did in r2: the sentence
drew neither model to the tool.
