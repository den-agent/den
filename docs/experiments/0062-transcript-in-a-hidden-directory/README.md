# 0062 The marker says a workspace search may skip the transcript
Status: accepted

## Why
A compaction saves what it replaces in `/workspace/.agent/history/`,
and the marker names the file. In E0061-r1 and E0061-r2,
`compact_long_old_detail` failed five of ten trials on gpt-5.6-terra the
same way: it searched the workspace with `rg ... .`, which skips hidden
directories, never named the file, and answered that the quote was not
there. claude-haiku-5-5 named the file and passed every trial.

Moving the transcript out of `.agent` would put den's files among the
user's, and searching hidden files by default (a ripgrep config with
`--hidden`) would also search files such as `.env` on every search, so
the change is to the words.

## Change
The marker's sentence on the transcript gains one:

```text
The full text of what was compacted is in /workspace/.agent/history/0001.md; search it for a detail the summary lacks. A search of the whole workspace may skip it, since its directory is hidden: search the file by its path.
```

With several transcripts, the same in the plural.

Decided before the run: E0062-r1 on the code of E0061-r1 with this
change, claude-haiku-5-5 and gpt-5.6-terra, five trials, on
`compact_long_old_detail` (before: E0061-r1) and the regression
scenarios that use or must not use the transcript:
`compact_detail_in_transcript`, `compact_twice`, their `_asked` arms,
and `compact_transcript_not_needed` (before: E0059-r1). Accepted if
`compact_long_old_detail` passes at least four of five on each model,
and every regression scenario passes every trial, in particular the one
that must not read the transcript.

## Risks
- The model reads the transcript when it does not need to.

## Results
E0062-r1: `compact_long_old_detail` passed every trial on both models,
from 2/5 on gpt-5.6-terra before; every regression scenario on the
transcript passed every trial, and the one that must not read it read
nothing.

## Decision
Accepted.
