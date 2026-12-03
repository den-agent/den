# 0059 A compaction the caller asks for
Status: accepted

## Why
Compaction (0050) runs only when a request would reach the size limit,
300K tokens by default. A person who wants a long conversation to cost
less or to start fresh on the same work cannot ask for one, as they can
with `/compact` in other assistants. The caller has no way either: the
only turn den takes ends with an answer to a user message.

## Change
A turn may set `compact`. It runs no model call but the summary: the
history is compacted whatever its size, the marker is added, and the
turn ends with stop `done`. The history may end with any message but a
marker, so a finished conversation, whose last message is an answer,
can be compacted between two requests. The turn takes no attachments,
steer or pause; a stop ends it.

The summary call is 0050's, with its first line changed, since the size
limit has not been reached:

```text
[the conversation is being compacted: the messages so far will be replaced by a summary you write now, and the work goes on from it]
```

The rest of the ask and the marker are unchanged. The kept tail is
0050's: the newest messages within 20K tokens (an eighth of a lower
limit), and none of a history that fits it whole.

In the eval, each 0050 scenario that compacts before its first model
call gets an `_asked` arm: a turn with `compact` runs on the earlier
turns, in the same workspace, then the request runs with compaction
off. Unlike the size-limit arm, the summary is written before the
request exists, so it cannot pick out what the request will need.

Decided before the run: E0059-r1, the six text scenarios
(`compact_image_again` needs a model that sees images), their size-limit
arm and their `_asked` arm, claude-haiku-5-5 and gpt-5.6-terra, five
trials each. Accepted if every `_asked` arm passes at least four trials
of five on each model, or no fewer than its size-limit arm. A failure
is read in the transcripts before any change, and a change is a new run.

## Risks
- The summary is written with no request to aim at, so a detail a later
  request needs may be left out more often than at the limit; the
  transcript is still there to search.
- "is being compacted" with no reason may read as a fault, and the model
  may say so in the summary or in the next answer.

## Results
E0059-r1: every `_asked` arm passed every trial on both models, as did
the size-limit arms; the `_asked` arms moved to regression. No answer or
summary read the compaction as a fault.

## Decision
Accepted: a turn may set `compact`, with the ask's first line as above.
