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

## Example
The fix, in edit's input and description:

```diff
- {path, old_text, new_text}
+ {path, edits: [{old_text, new_text}, ...]}
- Replace one piece of text in a file. old_text must match the file exactly and occur once; include enough of the lines around it to make it unique.
+ Replace pieces of text in a file, in one call. Each old_text must match the file exactly and occur once in it; include enough of the lines around it to make it unique. Either all the edits are made, or none.
```

and in its results:

```diff
- edited /workspace/settings.py
+ made 5 edits to /workspace/settings.py
+ edit 2 of 5: old_text not found in /workspace/settings.py. No edit was made.
```

The transcripts of E0003-r1 and E0004-r1 are not kept. In
`edit_several_places` (five changes to settings.py), the edit arm of
E0003-r1 made one edit call per change, each answered
`edited /workspace/settings.py`. In E0004-r1 every run made one call
with four or five replacements.

What went wrong after (E0004-r1, `edit_keeps_tabs:edit`, claude-haiku-5-5):
the list sent as a broken JSON string, refused by the schema (the error
built from the code); the next call worked:

```text
edit {"path": …, "edits": "[{\"old_text\">test:\n\tgo test ./...\n"}
invalid input for edit: field "edits": got string, want array
```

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
