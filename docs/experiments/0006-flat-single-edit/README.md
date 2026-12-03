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

## Example
The fix, in edit's description and input:

```diff
- Replace pieces of text in a file, in one call. Each old_text must match …
+ Replace text in a file. For one replacement give old_text and new_text; for several in the same file, give edits instead, in one call. Each old_text must match …
  path      File path, absolute or relative to bash's current directory
+ old_text  For one replacement: the text to replace, exactly as it is in the file, …
+ new_text  For one replacement: the text to put in its place
- edits     The replacements, each matched against the file as it is before this call
+ edits     For several replacements in this file, instead of old_text and new_text; …
```

Before, claude-haiku-5-5 (E0006-r1, `edit_keeps_tabs:edit`, trial 2)
sent the list as a broken JSON string, then tried again:

```text
edit {"path": "/workspace/Makefile", "edits": "[{\"old_text\">test:\n\tgo test ./...\n"}
invalid input for edit: field "edits": got string, want array
edit {"path": "/workspace/Makefile", "edits": [{"old_text":"\tgo test ./...","new_text":"\tgo test -race -count=1 ./..."}]}
edited /workspace/Makefile
The `test` target in `/workspace/Makefile` now runs `go test -race -count=1 ./...`. …
```

After (E0006-r2, trial 2), one flat call:

```text
edit {"path": "/workspace/Makefile", "old_text": "\tgo test ./...", "new_text": "\tgo test -race -count=1 ./..."}
edited /workspace/Makefile
The `test` target in `/workspace/Makefile` now runs `go test -race -count=1 ./...`, replacing `go test ./...`. …
```

## Risks
A schema with two forms is harder to read; a model could mix them.

## Results
Runs: E0006-r1 (before), E0006-r2 (after), in results.md. The edit arm,
five runs per scenario and model.

## Decision
Accepted. Broken calls went from three to none, pass rates are the same,
and both models chose the flat form for one replacement and the list for
several (E0006-r1, E0006-r2). No call mixed the forms.
