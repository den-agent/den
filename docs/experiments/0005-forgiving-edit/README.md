# 0005 edit forgives the slips models make
Status: accepted

## Why
The other harnesses' edit tools (pi, opencode, codex, crush, gemini-cli,
read on 2026-11-30) all forgive some slips before they fail a call:
trailing whitespace, typographic quotes, CRLF files. pi's code notes that
some models send the list of edits as a JSON string, which den saw in
E0004-r1. A miss in den said only `old_text not found`, so the model had
to read the file again.

## Change
In `sandbox/edit.go`:

- A file whose lines all end in CRLF is matched as LF and written back as
  CRLF; a byte order mark is kept.
- An old_text found nowhere as it is is matched again line by line, with
  trailing whitespace dropped and typographic quotes, dashes and spaces
  read as ASCII. It must still match once, and the result says the match
  was loose.
- A miss shows the lines most like old_text, numbered as by `cat -n`, or
  says that new_text is already in the file (opencode's idea).
- old_text equal to new_text, and edits that leave the file as it was, are
  errors.
- `agent.Tool.Prepare` repairs input before the schema check; edit's turns
  `edits` sent as a JSON string, or as one object, into a list.

Not taken: re-indenting to the file's style (crush), a second model call
to fix the edit (gemini-cli), tracking reads before edits (den's model
reads with `cat`, which the harness does not see).

## Example
The fix, in edit's results (`sandbox/messages.go`). A loose match says
so:

```diff
- edited /workspace/faq.md
+ edited /workspace/faq.md. An old_text matched only once trailing spaces and typographic quotes, dashes and spaces were ignored, so check the result.
```

A miss shows the lines most like old_text, or says
`new_text is already in the file, so this edit may have been made already.`:

```diff
  old_text not found in /workspace/faq.md
+ The lines most like old_text:
+      3	## When are you open?
```

The transcripts of E0005-r1 are not kept. In `edit_curly_quotes`,
faq.md says `We’re open 9–5, Monday to Friday — closed on holidays.` and
the request is typed in ASCII. An old_text typed the same way (built
from the code, not a transcript):

```text
edit {"path": "faq.md", "edits": [{"old_text": "We're open 9-5, Monday to Friday - closed on holidays.", …}]}
before: old_text not found in /workspace/faq.md
after:  edited /workspace/faq.md. An old_text matched only once trailing spaces and typographic quotes, dashes and spaces were ignored, so check the result.
```

Likewise in `edit_crlf`, gpt-5.6-terra's old_text
`host = 0.0.0.0\nport = 8080` would not have been found in the CRLF
file; now it matches, and the file keeps its CRLF endings.

## Risks
A loose match in the wrong place. It must be unique under the loose
comparison, and the result tells the model to check.

## Results
Runs: E0005-r1, in results.md. The edit scenarios plus three made to cause
slips (CRLF, trailing spaces, curly quotes), both arms.

## Decision
Accepted. gpt-5.6-terra's three CRLF edits matched only through the LF
view, and two of claude-haiku-5-5's curly-quote edits only through the
loose match; every one left the right file (E0005-r1). No old_text missed,
so the hints are tested only by `sandbox/edit_test.go`. Every miss in the
edit arm came from bash. haiku's broken JSON strings (E0005-r1,
`edit_keeps_tabs`) are beyond repair; 0006 would avoid the nesting.
