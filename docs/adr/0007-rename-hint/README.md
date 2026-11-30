# 0007 A rename matches whole words
Status: accepted

## Why
The most common wrong file is a rename done through bash by substring:
`get_user` → `fetch_user` also changes `get_user_count` and `get_username`
(D0003-r1, D0004-r1, D0005-r1, D-suite-r1). It happens with or without
edit offered, and the model reports the rename as done.

## Change
One line in the harness section, under Commands: replace whole words only,
with a word-boundary `sed` or `re.sub`, never a plain text replace; then
search the new name without `-w`, where a longer name shows a mistake.

## Risks
One more line in every request, about a task most turns never do. A first
wording made things worse (D0007-r2), so the words matter.

## Results
Runs: D0007-r1 (before), D0007-r2 (first wording), D0007-r3 (second
wording), in results.md. The rename scenario in both arms, ten runs per
arm and model.

## Decision
Accepted, with the second wording. gpt-5.6-terra's renames went from
16/20 right to 19/20, after 10/20 with the first wording, which told it to
check with `rg -w`, a check that hides the mistake (D0007-r1 to
D0007-r3). claude-haiku-5-5 was right every time in all three. The line is
in every request; the whole suite after it (D-suite-r2) moved nothing
beyond the noise of three runs.
