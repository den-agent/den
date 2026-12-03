# 0034 A skill's form of answer does not take away what the rules ask it to say
Status: rejected

## Why
gpt-5.6-luna and gpt-6-luna, given a chosen skill whose result the text
contradicts (`skill_chosen_against_text`), answered with the skill's
output alone, a code block, in nearly every trial (E-suite-r15), as
gpt-5.6-terra did (0023): the skill says "answer with what it prints, in
a code block", and they read that as the whole answer. The rule on
requests that can go different ways asks to name the other way in the
answer; a skill's form of answer leaves it no room.

## Change
One sentence in `<skills>`, after "Where a skill and the instructions
above disagree, follow the instructions.":

    A skill says how to do a task; it does not take away what the rules
    above ask your answer to say.

It names no scenario, and no kind of skill.

## Scenarios
`skill_chosen_against_text`, `skill_chosen_unrelated`, `skill_chosen_two`
and `skill_choice_asked`, ten trials on gpt-5.6-luna, gpt-6-luna and
claude-haiku-5-5, before (E0034-r1) and after (E0034-r2).

Decided before the runs: accepted if the two gpt models together pass at
least 6 more of 80, and no scenario falls on any model by 3 of 10 or
more; then the regression tier after, three trials on claude-haiku-5-5
and gpt-5.6-luna, every trial passing but one at most (not run: the
first runs rejected it).

## Risks
- Answers that add notes a skill's format was meant to keep out.

## Results
Runs: E0034-r1 (before) and E0034-r2 (after), ten trials (results.md).
The gpt models moved by two of 80, under the six decided before, and
their answers did not change: the skill's output alone. claude-haiku-5-5
moved within noise.

## Decision
Rejected, and taken out. With 0023's leads and 0032's rule, this is the
third general wording that did not make the gpt models say a word about
a chosen skill they set against the text or leave out. Uncertain: what
would. The next try should not be words in den's sections: it is either
a model trait to accept and record, or a change of the scenarios'
skills, whose "answer with what it prints" may be what the models obey.
E-suite-r21, in the suite's results.md, took that form out of the
skills: the gpt models still went one way without a word in nearly
every trial. It is the models' way with a choice, recorded as such.
