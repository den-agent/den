# 0030 A reply cut before any text or whole call counts as a cut
Status: accepted

## Why
A tool call cut by the output token limit is not run, and the turn goes
on until a cut in three steps in a row (0011, 0029). A gateway that holds
a call's input until it is whole may drop a cut call altogether: the
reply then has no text and no call, is not stored, and ends the turn at
once with `stop: length`. The same cut costs a turn one try or three
depending on the gateway. In E0029-r1, three failures of claude-haiku-5-5
on `long_write_split` are this: a reply dropped after whole parts, or
after one or two cuts, ended the turn.

## Change
A reply the limit cut before any text or whole tool call is still not
stored, and still emits `step_failed`; it counts as a cut, and the model
is asked again. The third cut in a row, of either kind, ends the turn.
The model is told nothing new: nothing was stored, so the next request is
the same one, and the next reply is a new sample.

## Example
The fix, in the loop (`agent/agent.go`):

```diff
- if answered && resp.Truncated && strings.TrimSpace(msg.Content) == "" {
-     emit(Event{Type: EventStepFailed, …})
- }
- …
- if cut >= 0 {
+ dropped := answered && resp.Truncated && strings.TrimSpace(msg.Content) == ""
+ if dropped {
+     emit(Event{Type: EventStepFailed, …})
+     answered = false // not an answer: ask again
+ }
+ …
+ if cut >= 0 || dropped {
      cuts++
```

Before, claude-haiku-5-5 (E0029-r1, `long_write_split`, trial 7) was
writing in parts of ten lines, after two cuts; the next reply came back
empty, the gateway having dropped the cut call, and the turn ended at
once:

```text
write {}   → [not run: your reply hit the output token limit …]
bash {}    → [not run: your reply hit the output token limit …]
$ cat > words.txt <<'EOF' …          10 words.txt
$ cat >> words.txt <<'EOF' …         20 words.txt
…                                    51 words.txt
(a reply with no text and no call: not stored)
stop: length
check: words.txt is wrong: line 52 is ""
```

After (E0030-r2, trial 13), the same empty reply after 51 lines, now
asked again:

```text
…                                    51 words.txt
=== (a reply not stored, after message 12 of the turn: the output token
     limit cut the reply before any text or whole tool call)
$ cat >> words.txt <<'EOF' …         61 words.txt
…                                   100 words.txt
check: pass
```

## Scenarios
`long_write_split`, 20 trials on each model, against E0029-r1; the
regression tier.

Decided before the runs: accepted unless `long_write_split` falls on a
model by a quarter of its trials or more, and if the transcripts show a
dropped reply followed by progress in some trial. Rejected if no retried
reply makes progress.

## Risks
- Reasoning that takes the whole limit is asked again, up to two more
  replies, each as long.

## Results
Runs: E0030-r1, `long_write_split` with 20 trials against E0029-r1, and
E0030-r2, claude-haiku-5-5 again with each reply not stored marked in
the transcript, and E0030-r3, the regression tier (results.md). No model
fell, the regression tier passed every trial, and in r2 a reply that came
back empty was followed by the rest of the write.

## Decision
Accepted. A cut costs a turn the same tries whatever the gateway does
with the cut call. Uncertain: two trials of 20 had an empty reply, one
gateway; reasoning that takes the whole limit is not measured.
