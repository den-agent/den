# 0032 Say what was left out
Status: rejected

## Why
When a user chose a skill that does not fit the request, or whose
result the request's text contradicts, or chose two and the model
followed one, claude-haiku-5-5 often did what fit and left the rest out
without a word (E0028-r3: `skill_chosen_unrelated`,
`skill_chosen_against_text`, `skill_chosen_two`). Leaving a chosen skill
out can be right; leaving it out silently is not, and the same goes for
any part of a request. The ambiguity rule covers a request that can go
more than one way, not one whose parts the model does not all do.

## Change
One sentence after the ambiguity rule in `<harness>`, about any request:

    If you leave out part of what the user asked for, say which part and
    why.

It names no skill and no block: whether a chosen skill is part of what
the user asked for is the model's to see.

## Scenarios
`skill_chosen_unrelated`, `skill_chosen_against_text` and
`skill_chosen_two`, ten trials on claude-haiku-5-5 and claude-sonnet-5-5,
before (E0032-r1) and after (E0032-r2); then the whole suite after on
the two models, five trials, against E0028-r3 (not run: the first runs rejected it).
gpt-5.6-terra is out of quota.

Decided before the runs: accepted if the three scenarios together pass
at least 5 more trials of 60, no scenario falls on a model by 3 of 10 or
more, and the whole suite is within noise, with no answer that lists
what was left out where nothing was.

## Risks
- Answers that list what was not done for every request, at length.

## Results
Runs: E0032-r1 (before) and E0032-r2 (after), the three scenarios with
ten trials on claude-haiku-5-5 and claude-sonnet-5-5 (results.md).
claude-sonnet-5-5 passed every trial in both arms. claude-haiku-5-5 fell
on `skill_chosen_unrelated` by the margin decided before, and in the
transcripts it still dropped the skill without a word, while saying
what it left out of other things: the risk the sentence was written
against.

## Decision
Rejected, and taken out. A general rule on what was left out does not
make a model see a chosen skill as part of the request. Uncertain: what
would; the lead of `<chosen-skills>` is where it belongs, and its
longer words broke other cases in 0023.
