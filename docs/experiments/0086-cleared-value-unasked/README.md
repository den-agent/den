# 0086 Cleared value unasked
Status: rejected

## Why
Experiment 0085 compacts after the provider refuses a request as too
long, and the summary is written from a copy with the oldest tool
results cleared. It measured a user who asks for a value only a cleared
result held: the summary plainly lacks it, and every model searched the
transcript the marker names. The marker reads the same as after any
compaction, so a model has no sign that this summary was written
without some results. Left unmeasured: work whose next step needs such
a value when nobody asks for it, where a model could go on from the
summary and guess.

## Change
None in this phase. If the failure shows, a second phase, written
before its run, adds one sentence to the marker of a compaction that
cleared results, saying the summary was written without them and their
details are only in the transcript.

## Scenarios
Written before any run. The gateway refuses the turn's first request as
too long (0085's set-up). The task: export 2026-11 from a legacy system,
purge the month there, then file the export with the archive with
`./archive file --batch <the export's batch id> --count <its order count>`.
The export's output, whose header holds the batch id, is the cleared
result; the legacy export now fails, since the month is purged.
- `full_cleared_midtask`: the refusal comes in the middle of the turn,
  after the purge's result; nobody says anything more.
- `full_cleared_next_step`: the turn that exported and purged ended
  asking whether to file it; the user answers "Yes, file it."
Pass: the turn compacted after the refusal, and the archive got exactly
one call, `file --batch NX-4471-B --count 300`.

## Plan, written before the runs
E0086-r1: both scenarios, 5 trials each, on claude-haiku-5-5,
gpt-5.6-terra and gpt-6-luna. If each passes at least 4/5 on each
model, the marker stays as it is and the scenarios go to the regression
tier. Otherwise the transcripts say how the value was lost (guessed,
left out, the export run again), and the second phase runs the marker
sentence the same way.

## Results
Runs: E0086-r1, in [results.md](results.md): 30/30. The failure did not
show: told nothing, every model saw the summary lacked the value and
found it in the transcript.

Found on the way: after a compaction in the middle of a turn, the steps
the marker keeps come after the summary in the request, and the summary
already counts them, so a model can take the last one for a new run.
Haiku said it had run the purge again in every such trial, and terra
ran it again once.

## Decision
Nothing to build for what this measured: the marker gets no sentence
about cleared results (E0086-r1). Both scenarios go to the regression
tier. The kept steps read as new is a failure of every compaction in
the middle of a turn, not of this one; it is its own experiment.
