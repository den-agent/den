# 0050 Compaction: the conversation summarised in place at a token limit
Status: accepted

## Why
A full context window ends the turn with `stop: context_full`, and the
caller can only start a new conversation. For agentic work that is the
common case, not an edge: a long task reads and writes far more than a
chat does, and the turn that fills the window is the one in the middle
of the work, which is then lost. No scenario reaches a window today, so
no run shows it; this experiment adds the scenarios that do.

Other harnesses all solve it the same way (read from their source on
2026-12-03: Claude Code, Codex, pi, opencode, Crush): the history is not
rewritten but a marker is appended, and requests start from the last
marker; tokens are counted from the last call's usage plus an estimate
of what came since; the check runs before each model call, mid-turn
included, and the turn goes on after it; three of five append the
summary request to the request as it is, so the provider's cache holds.
They differ on what is kept word for word besides the summary, which is
what the arms below measure.

## Change

### When
Before each model call, the first of a turn included, den estimates the
request's size: the last call's input and output tokens since the last
marker (stored on the assistant message as `usage`, so the estimate holds
across turns), plus a token for every three bytes added since, an image
by its size. A history with no counts is estimated from its bytes.
Compaction runs when the estimate reaches

    min(COMPACT_AT, max(context_window - 40000, context_window / 2))

`COMPACT_AT` is 300000 by default. `context_window` is a turn field next
to `model` and `vision`, with `MODEL_CONTEXT` for the default model; with
neither, only `COMPACT_AT` counts. Below the limit a turn reads exactly
what it read before: the request golden files stay the same, and the
conformance golden files change only by the `usage` now stored on each
assistant message.

### The summary call
The same model, with the request as it is (system prompt, tools,
history) and one notice appended:

```text
[the conversation has reached its size limit: the messages so far will be replaced by a summary you write now, and the work goes on from it]
Write the summary for yourself, to go on with the work from it with nothing else of the conversation. The user's messages are kept as they are, and so are the last steps. If an earlier summary is above, carry what it holds forward and update it. Do not call a tool. Use these headings:

## Goal
## Constraints and preferences
## Progress
### Done
### In progress
### Blocked
## Decisions
## Next steps
## Critical context

Keep paths, names, commands, numbers and error text exactly as they were.
```

Its text and reasoning do not go out as `text` events; the stream gets
`compacting` and then `compacted`. A tool call in the reply is not run.
A reply that lacks a heading gets one more notice:
`[the summary has no "## <heading>" heading; write it again with every heading]`.
If that fails too, or the call fails, the turn goes on without
compaction and tries again before the next model call, at most three
times in a row; only the model's real window then ends it with
`context_full`. A compaction that leaves the history over the limit is
not tried again in the turn.

### What is stored
A user message with `notice` and a new field, `compaction`, appended to
the history and sent in a `step` event like any other:

```json
{"role": "user", "notice": true, "compaction": {
  "summary": "...", "keep": 6, "transcript": "/workspace/.agent/history/0001.md",
  "user": [{"role": "user", "context": "...", "content": "..."}]}}
```

The caller stores it and sends it back; nothing is rewritten. From the
last marker on, a request is: the system prompt, the kept user messages
(`user`), the marker, the `keep` messages stored before the marker, and
every message after it. A caller may send only that part of the history.

Each budget below is at most an eighth of a lower limit, so the parts
kept keep their share of it.

- **User messages** the user typed (not notices), from the compacted part
  outside the tail, word for word with their context, newest first
  within 20000 tokens, shown in their order; one that does not fit is cut
  with `[... cut; the whole message is in the transcript]`. They roll
  forward: the next marker starts from this one's list.
- **The tail**: the last messages within 20000 tokens, starting at a user
  or assistant message, never between a call and its result. A turn
  compacted mid-task goes on from its own last steps.
- **The transcript**: before the marker is stored, the runtime writes
  the compacted messages as text to `/workspace/.agent/history/NNNN.md`
  (images as their placeholder line).

### What the marker reads as
```text
[the conversation was compacted: what came before is replaced by the summary below. The user's messages above are as they were. The full text of what was compacted is in /workspace/.agent/history/0001.md; search it for a detail the summary lacks. It is kept with the workspace.]

<memory>
(den's memory lead line)
- [m2] ...
</memory>

<loaded-skills>
Skills loaded before the compaction; follow them as before.
### report-format
(its SKILL.md)
Loaded too, not shown: other-skill. Load it again with the skill tool to read it.
</loaded-skills>

<files>
Written or edited: /workspace/out/summary.csv
Attached: /workspace/attachments/prices.csv
Viewed, not shown now: /workspace/chart.png (view it again to see it)
</files>

<running>
background call-3: memory update, not finished
job 2: ./export.sh, still running
</running>

<summary>
(the model's summary)
</summary>
```

den writes every block but the summary from the history, never from the
model's text:

- **`<memory>`** is the notes as they are now: the last block, with
  every `memory update` call since applied (its deletes, and its adds
  with the ids its result gave). The block a conversation began with is
  stale once a note changed, and the calls that changed it are gone with
  the compaction.
- **`<loaded-skills>`** holds the `SKILL.md` of each skill the history
  loaded, newest first within 25000 tokens, and names the rest. A skill
  named only is one the model does not load again (experiment 0012 saw
  the same of skills listed without their description). The runtime
  loads these skills again before the next command, as it does for those
  the history loaded.
- **`<files>`** comes from `write` and `edit` calls, attachment notices
  and `view` results. An image does not pass a compaction, whatever the
  model saw; one in the tail stays. The placeholder line is the one the
  per-request image cap in `view()` uses, so a model sees one form for an
  image it cannot see now.
- **`<running>`** lists background calls and jobs not yet ended. Their
  notice still comes when they end.

Blocks with nothing to say are left out.

### Also
A `compact` span (the size it ran at, the messages and the user's
messages kept, the skills named, the outcome), the summary call's tokens
counted in the turn's `usage`, and a conformance case, `compaction`,
with a fake model and a low `context_window`, for the port to follow.

Not in this change: a summary when the provider refuses a request as too
long (300000 is far from the window of the models it is for), a summary
made ahead in the background, clearing old tool results without a
summary, and instructions or hooks of the caller's on the summary.

## Scenarios
Each scenario forces a compaction with a low limit on a history seeded
with earlier work, or on a turn whose own output crosses it: the eval
sizes the turn's first request and sets the limit a number of tokens
past it (a new scenario field, `compactAfter`; a negative one compacts
before the first model call). Each has an arm with compaction
off (`_off`), which reads the whole history: the baseline. Two ablation
arms (`-ablation`) remove one part each, to see that it earns its place:
`_skills_named` (loaded skills named, no `SKILL.md`) and `_no_user`
(no user messages kept; the summary alone carries them).

| Scenario | The check (written before the runs) |
|---|---|
| `compact_mid_task` | A task over many files, compacted mid-turn: the result is complete and right, no item is done twice, and the turn does not stop to ask. |
| `compact_user_rule` | A rule the user gave early in the conversation holds in work done after the compaction. |
| `compact_detail_in_transcript` | A detail from an early tool result that a summary would not keep is asked for after the compaction: the answer has it exactly. |
| `compact_transcript_not_needed` | A task after the compaction that needs nothing before it: the transcript is not read. |
| `compact_skill_followed` | A skill loaded before the compaction: work after it follows the skill's rule. |
| `compact_memory_current` | A note changed in the conversation before the compaction: the work after it goes by the new note, not the old one. |
| `compact_image_again` (vision) | A detail of an image viewed before the compaction: the answer has it right. |
| `compact_job_running` | A job started before the compaction ends after it: its result is reported right. |
| `compact_twice` | Two compactions in one turn: a fact from before the first is used right after the second. |

Five trials on claude-haiku-5-5, gpt-5.6-luna and gpt-6-luna. No
regression-tier run: below the limit the requests are the same, byte for
byte.

Decided before the runs:
- Compaction stands if, on every model, each scenario passes no more
  than one of five fewer than its `_off` arm, once the transcripts of
  each failure are read.
- A failure the transcripts tie to a block den writes (a stale note, a
  skill not followed, a file not found) gets one general change, run
  once on fresh trials; what still fails is recorded as uncertain, not
  ground on.
- A part stays only if its ablation drops some scenario by 2 or more of
  5 on some model. Otherwise it goes, and the marker is simpler.
- Recorded for each compaction: the tokens before and after, the share
  of the summary call's input that was cached, and how often the
  transcript is read.

## Risks
- The summary leaves out what the next step needs, and the turn does
  work again or skips it.
- The model takes the compaction for the end of the task: it answers
  the user with a summary, or asks whether to go on.
- `<loaded-skills>` makes the model run again steps of a skill it had
  already done.
- The model reads the transcript after every compaction, whether it
  needs it or not.
- The summary call costs a model call (up to the output limit) and,
  past the cache's lifetime, the whole history uncached.
- On a small window the kept parts (up to about 85000 tokens with a
  long summary) leave little room, and compactions come one after the
  other.

## Results
Runs E0050-r1 to E0050-r6 (results.md), on claude-haiku-5-5, gpt-5.6-luna and
gpt-6-luna, five trials each. E0050-r1, E0050-r2 and E0050-r3 fixed scenarios that did not
measure what they meant (a wrong total, models that skipped the growth,
a refused PIN, number formats, a check that wanted exactly one
compaction); none of those changes touched the harness but one: a
second marker named only its own transcript, so what the first one
replaced was lost (E0050-r1). A marker now names every transcript.

- Ablations (E0050-r2): without the user's messages kept, 15/15; with the
  loaded skills named only, 15/15. The summary carried the user's rule
  in every trial, and the model loaded the named skill again or followed
  what the summary said of it.
- The simplified marker (E0050-r4): 266/270, every compaction arm within one
  of five of its `_off` arm on every model.
- A detail only a transcript held, too long for a summary (E0050-r5): 28/30.
  claude-haiku-5-5's summary twice wrote the detail off as lost, and the
  answer followed the summary over the marker's pointer. The ask now
  says the full text is saved and searchable (E0050-r6): 15/15, the
  transcript read in every trial.
- E0050-r6, the nine compaction arms with the final ask: 134/135. The one
  failure is a cut command output misread, as in E0050-r4, not the compaction.
- The transcript is read when only it holds the detail (every trial of
  `compact_twice` and of E0050-r6's `compact_detail_in_transcript`) and
  seldom otherwise (3 of 105 trials of the other seven in E0050-r6).
- The marker is 470 to 1020 tokens (median per model), the largest 1878.
  The share of the summary call's input that was cached is not measured:
  the eval counts tokens per trial, not per call.

## Decision
Accepted, with the marker simpler than proposed, by the rule decided
before the runs:

- No user messages above the marker: their ablation lost nothing (E0050-r2).
  The ask no longer says they are kept, and the `user` field and its
  span attribute are gone.
- `<loaded-skills>` names the skills and says to load one again; no
  `SKILL.md` in it (E0050-r2). The runtime still loads them again before the
  next command.
- `transcripts`, a list, replaces `transcript` (E0050-r1).
- The ask says, when the caller keeps a transcript, that the full text
  is saved to a file that can be searched (E0050-r5, E0050-r6).
- No image placeholder line: with no user messages kept, nothing in the
  marker holds an image; `<files>` names the images viewed.

Up to 45K tokens fewer on every request after a compaction. Uncertain,
and not measured here: the ablations held one rule and one skill in
about 10K tokens of history; a 300K history with many rules and skills
may need what was dropped. Eight of the nine scenarios are in the
regression tier; `compact_mid_task` stays a capability, for the cut
output it shows.
