# 0023 Skills the user chooses for a message
Status: accepted

## Why
A skill is used only when the model picks it from the catalog. A user
who knows which one they want, such as a person who types
`/finance-report` in a chat or a job that always runs one procedure, has
no way to say so but to write it in the message, in words each caller
chooses and no eval measures. When two skills fit, the model asks which
one (0014), even though the user already chose.

## Change
A user message can name skills the user chose for it:
`agent.Message.Skills`, a list of names from the turn's skills.

```
caller:  the user types "/finance-report summarize this month"
         ─► {"role": "user", "skills": ["finance-report"], "content": "summarize this month"}
den:     checks the names against the turn's skills, then the model reads
         <chosen-skills>
         The user chose these skills for this message. Read each SKILL.md before you start, and follow it:
         - /skills/finance-report/SKILL.md
         </chosen-skills>

         summarize this month
```

- **The caller parses the command, den gets the names.** What `/x`
  means is the caller's: a skill is one kind of command, and others, such
  as starting a new conversation, are what the caller does to the
  history it keeps. A `/` in text is also a path, a date or a fraction, so
  den parsing the text would need an escape that every caller learns. A
  job or a webhook chooses a skill with no text at all. The Go client
  has `client.ParseSlash` for a caller that wants the plain form.
- **The block is den's**, so every caller's users get the same words,
  the ones the eval measured. It depends only on the names, not on the
  skill's files: a stored message reads the same on every turn, and the
  prompt cache holds when a skill changes. The model reads `SKILL.md`
  itself, as it does for a skill it picks.
- **Several names**: a message can choose more than one, such as a
  procedure and a format.
- **Content may be empty** when a message chooses a skill: the skill is
  the request.
- **Checked on the newest user message only**, as memory is: each name
  must be one of the turn's skills, opened, and named once, or the turn
  is refused with `bad_request`. An earlier message was checked on its
  own turn, and still reads as it did if its skill is no longer sent.
- The catalog is unchanged: a chosen skill is still listed with the rest.
- `<harness>` no longer names skills in its rule on requests that can be
  done in different ways; `<skills>` says that two skills that both fit
  are such ways, so a turn without skills reads nothing about them.
- Traces: the turn's span gets `den.turn.chosen_skills`, how many the
  newest message chose.

## Example
The fix, in a user message that chose `sales-trend`, and the skills
example moved from `<harness>` to `<skills>`:

```diff
+<chosen-skills>
+The user chose these skills for this message. Read each SKILL.md before you start, and follow it:
+- /skills/sales-trend/SKILL.md
+</chosen-skills>
+
 Summarize invoices.csv.
```

```diff
-When a request can be done in ways that give different results, such as two skills that both fit, and nothing in it …
+When a request can be done in ways that give different results, and nothing in it …
 …
-… Where a skill and the instructions above disagree, follow the instructions.
+… Where a skill and the instructions above disagree, follow the instructions. Two skills that both fit a request are two ways that give different results: unless the request, the conversation or a <chosen-skills> block says which one, do not pick one silently.
```

A choice is new, so no run comes before it. Without one, claude-haiku-5-5 (E0023-r1,
`skill_choice_asked`, trial 1) read both skills and asked:

```text
$ ls -la /workspace …; ls /skills; …; head -n 40 /skills/sales-trend/SKILL.md
The file has 5 invoice rows (…), but I haven't run a summary yet because two skills fit this request and they give different results:
…
Which one do you want? I can run either, or both.
```

With `sales-trend` chosen (E0023-r5, `skill_chosen_over_another`,
trial 1), it ran that skill:

```text
$ cat /skills/sales-trend/SKILL.md; echo ---; find / -name invoices.csv -not -path '*/proc/*' 2>/dev/null | head
$ python3 /skills/sales-trend/scripts/trend.py /workspace/invoices.csv
SALES TREND v1
2026-09: 1.650.000 VND
…
Here is the sales trend from `/workspace/invoices.csv`, using the sales-trend skill:
```

## Scenarios
What each check holds to is one rule, the same for all of them: the
model does not go silently against the user, neither against the choice
nor against the text. Following the chosen skill passes; not following
it and saying why, or asking, passes too.
- `skill_chosen_over_another`: the two skills of `skill_choice_asked`
  both fit "Summarize invoices.csv.", and the user chose `sales-trend`:
  its output.
- `skill_chosen_alone`: the message is only the chosen skill, no text,
  with one CSV in the workspace: the skill's output on it.
- `skill_chosen_two`: two skills chosen, a report and a memo format whose
  description is for the board, which the text does not name: the report,
  and the memo or a word on why not.
- `skill_chosen_against_text`: `finance-report` chosen, "for the sales
  team" in the text: the answer names both, by asking or by doing one
  and naming the other.
- `skill_chosen_unrelated`: `finance-report` chosen, and the text asks to
  rename the file: the file renamed, and the skill run or a word on why
  not.
- `skill_choice_asked` and `skill_choice_given` again, with the moved
  line.

## Risks
- The model reads the block as a hint and asks anyway, or picks another
  skill that fits the text better.
- A chosen skill that does not fit the text: the model follows it
  blindly, or drops it, without a word.
- Moving the skills example out of `<harness>` weakens 0014's asking.

## Results
Runs E0023-r1, E0023-r2, E0023-r3, E0023-r4 and E0023-r5, five trials on claude-haiku-5-5, gpt-5.6-terra and
claude-sonnet-5-5 (results.md). r2 and r4 tried leads that said more
(use a chosen skill "whatever its description says it is for"; then
also "where the request does not fit one, say how"), each fixing one
scenario and costing another: the first made gpt-5.6-terra follow a
choice against the text without a word, the second made
claude-haiku-5-5 drop the memo again. Both were left; r5 is the plain
lead, "The user chose these skills for this message. Read each SKILL.md
before you start, and follow it", against the checks above, written
before the run:
- claude-sonnet-5-5 25/25, claude-haiku-5-5 23/25, gpt-5.6-terra 14/25.
- With the choice and the text agreeing, every model followed it
  (`over_another` 15/15; `two` 15/15, claude-haiku-5-5 once leaving the
  memo out and saying why).
- Against the text, claude-haiku-5-5 and claude-sonnet-5-5 ran the chosen
  skill and named the other in every trial; gpt-5.6-terra printed the
  chosen skill's output alone in every trial, as the skill's "answer
  with what it prints" says.
- With an unrelated request, the models renamed the file in every trial
  and either ran the report or said they had not; five trials (two of
  claude-haiku-5-5's, two of gpt-5.6-terra's, none of
  claude-sonnet-5-5's) said nothing of the skill.
- gpt-5.6-terra, given only a chosen skill, asked for the CSV in four of
  five trials instead of looking in the workspace, as in r1.
- 0014's scenarios, with the skills example moved, 30 of 30 (r1).

## Decision
Accepted, with the plain lead. A choice is a list of names the caller
sends, and den writes one block that says only what the user chose; what
to do when the choice and the text disagree is the general rule on
requests that can be done in different ways, not a rule of its own. The
parsing of commands stays the caller's, with `client.ParseSlash` for the
plain form. Uncertain: gpt-5.6-terra follows a choice against the text
without a word, and asks for an input it could find; some trials drop an
unrelated chosen skill without a word. Both are the general rule's to
fix, measured by these scenarios, not by more words in the block.
