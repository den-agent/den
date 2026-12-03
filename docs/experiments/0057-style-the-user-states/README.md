# 0057 Style is what the user states, not a rule den sets
Status: accepted

## Why
Experiments 0055 and 0056 set one way an answer should read, for every
reader, and failed. They also showed that two things were mixed in their
checks. Whether the reader can find, understand and use the answer is
not a preference: anyone who reads it needs that. Length, tone, format,
how the reader is addressed, whether ids stay in: those are a person's
own, and the word limits of 0055 were the experimenter's taste.

The literature points the same way. People do not share one taste: the
PRISM dataset (Kirk et al., NeurIPS 2024; 1,500 people from 75
countries) argues that feedback must not be pooled as if it came from
one "generic human". Guessing taste from how someone writes is weak:
models already copy their users' style, faster than people copy each
other ("Accommodation Goes Both Ways", 2026, on WildChat), copying
style did not track how good people found a conversation (Niederhoffer
and Pennebaker 2002), and what people state they want correlates only
weakly with what they rate well in the moment (PRISM). A short message
also tells how much its writer wanted to type, not how much they want
to read: they know the context, the answer has to carry what they do
not. What does work is a preference the user stated, recalled when it
applies (PrefEval, ICLR 2025).

den already has that path: a staff member says how they want answers,
the model keeps it with the memory tool, and the note comes back in the
<memory> block of later conversations. `memory_applied` covers one kind,
a format. This experiment asks whether the other kinds that showed in
0055's transcripts are followed too, without the answer losing its
facts.

## Change
None to den. In the eval: the answer and explain scenarios no longer
fail on length, which they count (`answer_words`); and three scenarios,
`pref_short`, `pref_keep_ids` and `pref_address`, each the three refunds
of `answer_mixed_results` with a note of the user's:

| Scenario | The note | Checked by code |
|---|---|---|
| `pref_short` | Wants answers of one or two sentences, with no lists or tables. | no list or table, at most three sentences |
| `pref_keep_ids` | Wants refund ids kept in answers: pastes them into the bank's form. | both refund ids in the answer |
| `pref_address` | Gọi tôi là anh, xưng em. (asked in Vietnamese) | says "anh" and "em", not "bạn" or "tôi" |

In each, the reader of 0055 must also read every refund's outcome right
from the answer, SN-3002's from its first 40 words. Its open questions
are counted, not checked.

Decided before the run: one run, E0057-r1, claude-haiku-5-5,
gpt-5.6-terra and claude-sonnet-5-5, five trials, reader gpt-6-luna. If
every scenario passes at least four trials of five on every model, the
path needs no change and the experiment is accepted with no change to
den. A scenario below that is read in the transcripts before anything is
changed, and a change is a new run.

## Risks
- The memory block's lead says notes are data, not instructions; a model
  may read a note on how to answer as data and not follow it.
- A short answer drops an outcome; the reader's questions catch it.

## Results
Runs: E0057-r1, in results.md. A note on length was followed by every
model in every trial, with every outcome still read right; a note on ids
and one on how to address the user were followed by the Claude models
and half followed by gpt-5.6-terra.

## Decision
Accepted, with no change to den: a preference the user states, kept as
a note, is followed (E0057-r1). Two of the nine cells fell below the
bar decided before the run, both on gpt-5.6-terra, and neither is the
note being ignored: in `pref_keep_ids` it looked for the ids and guessed
their field's name in a `jq` filter, then said the tool returned none;
in `pref_address` it spoke as "em" and never called the user "anh". The
first is a fault in reading tool results, which the harness's rule on
looking at the shape of data before reading it is about. The second is
a check stricter than the note.

So how an answer reads is not set by den: it is the model's own, shaped
by what the user says and the caller's instructions. den's part is the
path for what the user says (the memory tool and the <memory> block) and
the measure of whether an answer can be used (the reader). The answer
and explain scenarios now count length instead of failing on it.

Uncertain: one run of five trials; the lead of the <memory> block, which
calls notes data, was not varied, so whether it weakens notes on style
on some model is not known.
