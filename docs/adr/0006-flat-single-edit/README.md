# 0006 A single edit without the nested list
Status: proposed

## Why
Since edit takes a list (0004), claude-haiku-5-5 has sometimes sent the
list as a broken JSON string, which nothing can repair (D0004-r1,
D0005-r1, D-suite-r1, `edit_keeps_tabs`: in D-suite-r1, once in every run). It never did with old_text and new_text at
the top level (D0003-r1). pi notes the same of Opus 4.6.

## Change
edit also takes `{path, old_text, new_text}` for one replacement, beside
`{path, edits}`. The schema allows either form, not both.

## Risks
A schema with two forms is harder to read; a model could mix them.

## Results
Not measured. Plan: the `:edit` scenarios on both models, comparing failed
calls with D0005-r1.

## Decision
