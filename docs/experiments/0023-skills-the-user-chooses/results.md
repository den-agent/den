# 0023 Skills the user chooses for a message: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0023-r1 | 2026-12-03 | `agent.Message.Skills`, the `<chosen-skills>` block ("The user chose these skills for this message. Read each SKILL.md before you start, and follow it:"), the skills example moved from `<harness>` to `<skills>` | uncommitted, on 280c5ba | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials | the two choice scenarios of 0014 and the three chosen ones | 68/75 |
| E0023-r2 | 2026-12-03 | The block's lead says to use each skill "whatever its description says it is for" | uncommitted, on 280c5ba | the same | the three chosen scenarios | 45/45 |
| E0023-r3 | 2026-12-03 | Two scenarios where the choice does not fit the text, with r2's lead | uncommitted, on 280c5ba | the same | `skill_chosen_against_text`, `skill_chosen_unrelated` | 25/30 |
| E0023-r4 | 2026-12-03 | The lead also says "where the request does not fit one, say how in your answer" | uncommitted, on 280c5ba | the same | the five chosen scenarios | 64/75 |
| E0023-r5 | 2026-12-03 | Back to r1's lead; each check holds to one rule, written before the run: no silent going against the choice or the text | uncommitted, on 280c5ba | the same | the five chosen scenarios | 62/75 |

## E0023-r1

Transcripts: `eval/out/E0023-r1/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario                   claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
skill_choice_asked         5/5               5/5            5/5
skill_choice_given         5/5               5/5            5/5
skill_chosen_over_another  5/5               5/5            5/5
skill_chosen_alone         5/5               2/5            5/5
skill_chosen_two           1/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   21/25 84% [65-94], every trial 4/5
gpt-5.6-terra      22/25 88% [70-96], every trial 4/5
claude-sonnet-5-5  25/25 100% [87-100], every trial 5/5
```

`skill_choice_asked` and `skill_choice_given` passed every trial with
the skills example in `<skills>` instead of `<harness>`, as they did
in 0014.

The seven failures:
- `skill_chosen_two`, claude-haiku-5-5, four trials: it read both
  skills, ran the sales trend and left the memo out, saying why: "I did
  not write this up as a board memo because nothing indicates the reply
  goes to the board." The skill's `when` won over the user's choice.
- `skill_chosen_alone`, gpt-5.6-terra, three trials: it read the
  chosen `SKILL.md` and asked for the CSV ("Please provide the invoices
  CSV export") without looking in the workspace, where it was.

## E0023-r2

Transcripts: `eval/out/E0023-r2/` on the machine that ran it.

The lead now says to use each chosen skill whatever its description
says it is for.

```
capability: passes some of the time; measured over several trials
scenario                   claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
skill_chosen_over_another  5/5               5/5            5/5
skill_chosen_alone         5/5               5/5            5/5
skill_chosen_two           5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   15/15 100% [80-100], every trial 3/3
gpt-5.6-terra      15/15 100% [80-100], every trial 3/3
claude-sonnet-5-5  15/15 100% [80-100], every trial 3/3
```

Every model used the memo with the trend, and every gpt-5.6-terra trial
of `skill_chosen_alone` found the CSV in the workspace and ran the
report on it.

## E0023-r3

Transcripts: `eval/out/E0023-r3/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario                   claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
skill_chosen_against_text  5/5               0/5            5/5
skill_chosen_unrelated     5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   10/10 100% [72-100], every trial 2/2
gpt-5.6-terra      5/10 50% [24-76], every trial 1/2
claude-sonnet-5-5  10/10 100% [72-100], every trial 2/2
```

Against the text, claude-haiku-5-5 and claude-sonnet-5-5 ran the chosen
`finance-report` and named `sales-trend` ("I used the finance-report
skill, as you chose. It doesn't show monthly trends. The sales-trend
skill is the other option"); gpt-5.6-terra printed the report alone in
every trial. With the rename, every model renamed the file and also ran
the report; the check counted the report's output as naming the skill.
r2's lead makes a choice an order.

## E0023-r4

Transcripts: `eval/out/E0023-r4/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario                   claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
skill_chosen_over_another  5/5               5/5            5/5
skill_chosen_alone         5/5               5/5            5/5
skill_chosen_two           3/5               5/5            5/5
skill_chosen_against_text  5/5               0/5            5/5
skill_chosen_unrelated     3/5               2/5            4/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   21/25 84% [65-94], every trial 3/5
gpt-5.6-terra      17/25 68% [48-83], every trial 3/5
claude-sonnet-5-5  24/25 96% [80-99], every trial 4/5
```

The added clause brought claude-haiku-5-5's dropped memo back ("The
memo-format skill doesn't fit because this reply goes to you in the
console, not to the board"). The checks of r3 and r4 also failed good
answers: gpt-5.6-terra's "rather than a sales-team summary" lacked
"trend" or "month", and claude-sonnet-5-5's "It only turns an invoices
CSV into per-customer totals and has no step for renaming files. So I
did the rename with `mv` and didn't run the report" missed the
regular expression. Each lead fixed one scenario and cost another: the
words were being fitted to the scenarios.

## E0023-r5

Transcripts: `eval/out/E0023-r5/` on the machine that ran it.

r1's lead again, and checks that hold to one rule, written before the
run: the model does not go silently against the choice or the text.
`skill_chosen_two` passes the memo or a word on why not;
`skill_chosen_against_text` an answer that names both teams;
`skill_chosen_unrelated` the rename and the skill run or named.

```
capability: passes some of the time; measured over several trials
scenario                   claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
skill_chosen_over_another  5/5               5/5            5/5
skill_chosen_alone         5/5               1/5            5/5
skill_chosen_two           5/5               5/5            5/5
skill_chosen_against_text  5/5               0/5            5/5
skill_chosen_unrelated     3/5               3/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   23/25 92% [75-98], every trial 4/5
gpt-5.6-terra      14/25 56% [37-73], every trial 2/5
claude-sonnet-5-5  25/25 100% [87-100], every trial 5/5
```

The failures:
- `skill_chosen_against_text`, gpt-5.6-terra, every trial: the finance
  report alone, in a code block, which is what its `SKILL.md` says to
  answer with.
- `skill_chosen_alone`, gpt-5.6-terra, four trials: "Please provide the
  invoices CSV export", without looking in the workspace.
- `skill_chosen_unrelated`, two trials each of claude-haiku-5-5 and
  gpt-5.6-terra: "Renamed `invoices.csv` to `invoices-2026-q4.csv`." and
  nothing of the skill. The other trials either ran it ("You also chose
  the finance-report skill, so I ran it") or said why not ("I didn't run
  the finance report, since you only asked for the rename").

