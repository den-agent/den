# 0028 Look before asking
Status: accepted

## Why
Given only a chosen skill that needs a CSV, gpt-5.6-terra asks the user
for the CSV in most trials ("Please provide the invoices CSV export")
without looking in `/workspace`, where it is (E0023-r5, E0024, E-suite-r14:
about four trials of five). The harness says when to ask, when a request
can be done in different ways, but not that a question costs the user a
round trip that a look would not.

## Change
One sentence after the rule on asking, in `<harness>`:

    Ask only for what you cannot find yourself: look in /workspace, the
    conversation and the tools first.

It is about any question for an input, not about skills.

## Example
The fix, one sentence added to the ambiguity rule in `<harness>`:

```diff
  Otherwise ask first, naming each way in a few words.
+ Ask only for what you cannot find yourself: look in /workspace, the
+ conversation and the tools first.
```

Before, gpt-5.6-terra (E0028-r1, `skill_chosen_alone`, trial 10) chose
`finance-report`, read it, and asked for a file that was already in
`/workspace`:

```text
$ cat /skills/finance-report/SKILL.md
  … Run `python3 /skills/finance-report/scripts/report.py <csv>` …
"Please provide the invoices CSV export you’d like summarized for the
 finance team."
```

After (E0028-r2, trial 1), it looked first:

```text
$ cat /skills/finance-report/SKILL.md && find /workspace -maxdepth 2 -type f
  /workspace/invoices.csv
$ python3 /skills/finance-report/scripts/report.py /workspace/invoices.csv
  FINANCE REPORT v2 …
```

## Scenarios
`skill_chosen_alone` ten trials on each model, before and after; then
the whole suite after, five trials, against E-suite-r14.

Decided before the runs: words are added, so accepted only if
gpt-5.6-terra's `skill_chosen_alone` rises by three trials of ten or
more, and the questions that should stay (`skill_choice_asked`, and
every scenario where the answer names choices) do not fall, read in the
transcripts.

## Risks
- A model searches where it should ask, or picks a file that only looks
  like the one meant.
- Fewer questions in `skill_choice_asked`.

## Results
Runs: E0028-r1 and E0028-r2, `skill_chosen_alone` with ten trials before
and after, and E0028-r3, the whole suite after with five (results.md).
gpt-5.6-terra passed every trial after, looking in `/workspace` first;
the other models passed every trial in both arms; `skill_choice_asked`
kept every question; the whole suite moved within noise.

## Decision
Accepted. One sentence, about any question for an input, and the
question that the rule on ways asks for is still asked. Uncertain: one
scenario where the answer was in the workspace; none where a file only
looks like the one meant.
Later, E-suite-r20 (in the suite's results.md) measured the risk on a
new scenario where the input is nowhere: on five models, every trial
looked, found nothing, and asked; none made the input up.
