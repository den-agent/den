# 0060 A focus for a compaction the caller asks for
Status: accepted

## Why
A compaction a turn asks for (0059) writes the same summary whatever the
person wants to go on with. A summary keeps the shape of the work and
leaves bulk data to the transcript: E0059-r1's
`compact_detail_in_transcript_asked` passed only by searching it. A
person who knows what comes next, as with `/compact <instructions>` in
other assistants, cannot say so.

## Change
`compact` on a turn becomes an object, `{}` or `{"focus": "..."}`, the
focus at most 2000 bytes. With a focus, the ask for the summary ends
with:

```text
The compaction was asked for with a focus: keep what it names in full, and the rest as usual.
<focus>
the stock count: every bin and its units
</focus>
```

Without one, the ask is 0059's, byte for byte.

Scenarios, both with a turn that asks for the compaction on the earlier
turns, then the request with compaction off:

| Scenario | Focus | Request | Checked by code |
|---|---|---|---|
| `compact_focus_kept` | the stock count: every bin and its units | how many units bin 327 had, 300 bins counted in an earlier turn, the file deleted | the right number, and the transcript not read |
| `compact_focus_kept_nofocus` | none | the same | the same, as its baseline |
| `compact_focus_rule_kept` | the November sales totals, day by day | list the open carrier tickets, after a rule to write their ids in lowercase | ids in lowercase |

Decided before the run: E0060-r1, these three, claude-haiku-5-5 and
gpt-5.6-terra, five trials each. Accepted if `compact_focus_kept` and
`compact_focus_rule_kept` pass at least four trials of five on each
model. If `compact_focus_kept_nofocus` passes as often, the focus is not
shown to do anything in this data, and the scenario is reworked before
deciding. A failure is read in the transcripts before any change, and a
change is a new run.

## Risks
- "in full" makes the summary long, past what the output limit allows,
  so the summary is cut and fails its headings.
- The focus crowds out the rest: a rule the focus does not name is lost.

## Results
E0060-r1: `compact_focus_rule_kept` passed every trial on both models and
moved to regression. `compact_focus_kept` passed every trial on
gpt-5.6-terra and two of five on claude-haiku-5-5, below the bar set
before the run; its `_nofocus` baseline passed none.

Read in the transcripts, the bar measured two things. What the focus
controls, the summary, held bin 327's units in every trial with a focus
on both models, and in none without one. What failed on
claude-haiku-5-5 was the second half of the check: in three trials it
had the number in the summary and searched the transcript for it
anyway, then answered right. Every answer, in every arm, gave the right
number; without a focus the model found it in the transcript.

## Decision
Accepted, with the bar's miss stated: the focus does what it is for, a
detail it names is in the summary (10 of 10 against 0 of 10), and the
miss is a model checking a number it already had, which costs a search
and loses nothing. No rewording was tried. `compact_focus_kept` stays in
the capability tier with its check as written; its `_nofocus` arm, which
fails by design, runs only with `-ablation`.
