# 0004 Several replacements in one edit call
Status: accepted

## Why
With one replacement per call, five changes to one file took twice the
calls of bash alone (E0003-r1, `edit_several_places`).

## Change
edit takes `{path, edits: [{old_text, new_text}, ...]}`. Each old_text is
matched against the file as it was before the call and must occur once;
edits must not overlap; either every edit is made or none, and an error
names the edit that failed. The same semantics as pi's edit tool. crush's
multiedit applies edits in sequence and keeps the ones that worked, which
can leave a file half changed.

## Risks
A nested list in the input: some models send it as a JSON string.

## Results
Runs: E0004-r1, in results.md. The edit arm again, against the edit arm of
E0003-r1.

## Decision
Accepted. Both models put four or five changes in one call, and the calls
for `edit_several_places` fell to about those of bash alone (E0004-r1
against E0003-r1). haiku once sent `edits` as a JSON string with a tab in
it; the schema error made it try again, and the second call worked. 0005
repairs a well-formed string; a broken one still costs a call.
