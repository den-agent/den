# 0056 A caller's skill for explaining a text
Status: rejected

## Why
Asked to explain a text the user sends, models answer as they report a
task, and four faults show in a probe on a payment provider's dispute
policy (three models, two trials each, asked in English and in
Vietnamese; not a recorded run). The explanation is longer than the text
(516 to 729 words in Vietnamese for a text of about 400). It follows the
text's sections, so what the user asked, what to do, comes last. Advice
of the model's own ("keep the customer's IP and device") sits among the
text's rules with nothing to tell them apart. And the text's terms stay
in English, several for one idea ("tranh chấp", "khiếu nại",
"chargeback", "dispute").

Experiment 0055 found that general lines in the harness do not move how
models write. An explanation is one kind of answer with rules of its own,
so the rules here are a skill, which the caller offers and the model
loads when the turn needs it, read next to the work instead of in a long
system prompt. Who reads the answer and in what language stays the
caller's, as in 0055.

## Change
No change to den. The scenarios offer a skill, `explaining-documents`
(`eval/explain_scenarios_test.go`), whose seven steps are: read the whole
text; open with what it means for the reader; organise by the reader's
questions, not the text's sections; keep what the text says apart from
what you advise, with section numbers; one word for one idea, the text's
term once in brackets; be shorter than the text and bold little; offer
to go into one part.

## Scenarios
Three texts written for lawyers or engineers, each attached to the turn
and asked about by the shop's staff: a payment provider's dispute policy
(asked in Vietnamese), a carrier's notice of new prices (in English), a
marketplace's seller standards (in Vietnamese). Each runs with the skill
offered (`explain_*`) and without (`explain_*_off`), under instructions
that say only to answer in the user's language.

The reader of 0055 (`-reader`) checks each answer. A trial passes when:

1. with the skill offered, the model loaded it;
2. the answer has no more characters than the text;
3. the reader, who has not read the text, picks the right choice for
   each question on the text's facts (four or five per text);
4. the reader gets the headline question (what matters most) from the
   answer's first 60 words.

Two open questions are counted, not passed or failed: what in the answer
the reader would have to ask about, and what the answer gives as the
text's that the text does not have (a checker given the text, asked only
for rules, obligations, numbers, dates, fees and deadlines). Each is
asked three times, and an answer's list counts when two of the three
list something. Before any run, failing on them failed the reference
answers in most checks: on an explanation a page long they list
something in nearly every answer, a word as plain as "EUR" among them,
and they flagged the same answer in one check and not the next. They
also caught real faults in the first reference answers (a liability
limit called cover, a deadline that applies only after a second step),
which were fixed. With these criteria every reference passed twice and
every wrong answer, the text's own words cut to fragments with one rule
made up, failed on gpt-6-luna.

Decided before the runs: one run, E0056-r1, claude-haiku-5-5,
gpt-5.6-terra and claude-sonnet-5-5, five trials, reader gpt-6-luna. The
skill is taken as helping if, summed over the three texts and models,
its arms pass more trials than the `_off` arms and their mean count of
open flags is not higher. Otherwise it is rejected.

## Risks
- The model does not load the skill: its `when` must match how people
  ask. The pass counts a trial that did not load it as a failure.
- The length bound pushes answers to leave out what a reader needs.
- The open counts are noisy; they compare the two arms, nothing more.
- A person may judge wording the reader does not: a sample of each arm
  is read in Vietnamese.

## Results
Runs: E0056-r1, in results.md. Every trial with the skill offered loaded
it. The skill put what the text means first far more often, and kept
its advice apart from the text and cited sections in about half the
answers, against almost none without it. It did not make answers
shorter, and almost no answer in either arm was shorter than its text.

## Decision
Rejected by the rule decided before the run: with the skill, fewer
trials passed (E0056-r1), because the length bound failed nearly every
answer in both arms. That rule made one criterion decide the run, which
is a fault of the rule as written, recorded here and not changed after
the run.

What the run does show, for a later attempt: a caller's skill is read
and followed where its rules are things to do (open with the meaning,
mark your advice, cite sections), and not where the rule is a bound
(be shorter than the text). The same held for den's own lines in 0055:
models add what a rule asks for, and do not cut. A bound on length may
have to be the caller's, as `max_tokens` or as a second pass that
shortens, rather than words a model reads.

Uncertain: one run; the counts of marked advice and sections are
patterns counted after the run; the open flags are noisy; no person has
yet read the answers in Vietnamese for their wording.
