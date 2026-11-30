# 0007 A rename matches whole words
Status: proposed

## Why
The most common wrong file is a rename done through bash by substring:
`get_user` → `fetch_user` also changes `get_user_count` and `get_username`
(D0003-r1, D0004-r1, D0005-r1, D-suite-r1). It happens with or without edit offered,
and the model reports the rename as done.

## Change
One line in the harness section, for example: "To rename an identifier,
match whole words (`\b`, `rg -w`) and check with `rg -w` that only the
intended names changed."

## Risks
One more line in every request, about a task most turns never do.

## Results
Not measured. Plan: `edit_rename_across_files` on both models, 10 runs per
arm, against D0005-r1.

## Decision
