# 0006 A single edit without the nested list
Status: accepted

## Why
Since edit takes a list (0004), claude-haiku-5-5 has sometimes sent the
list as a broken JSON string, which nothing can repair (E0004-r1,
E0005-r1, E-suite-r1, `edit_keeps_tabs`). It never did with old_text and
new_text at the top level (E0003-r1). pi notes the same of Opus 4.6.

## Change
edit takes `{path, old_text, new_text}` for one replacement, or
`{path, edits}` for several. `prepareEdit` turns the first form into the
second before the schema check, so the rest of edit is unchanged. An
old_text without new_text, or both forms in one call, is an error (a
missing new_text must not delete text).

## Risks
A schema with two forms is harder to read; a model could mix them.

## Results
Runs: E0006-r1 (before), E0006-r2 (after), in results.md. The edit arm,
five runs per scenario and model.

## Decision
Accepted. Broken calls went from three to none, pass rates are the same,
and both models chose the flat form for one replacement and the list for
several (E0006-r1, E0006-r2). No call mixed the forms.
