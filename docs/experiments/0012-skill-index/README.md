# 0012 The skills past the catalog's budget are described in /skills/INDEX.md
Status: superseded by 0013

## Why
The catalog in the system prompt holds the skills' descriptions up to
`MaxCatalogBytes` (8KB), in the turn's order; the skills after that were
listed by name, with "by name only, search their SKILL.md for a
description". In E-suite-r13 that did not work: with the same 41 skills
and the one that fits listed last, every model found it when its
description was in the prompt (`skill_among_many`, 15/15), and 3 of 15
trials did when it was listed by name only (`skill_by_name_only`). The
Claude models never looked; terra searched by name. A description written
as YAML over several lines (`description: >`) also defeats a grep for
`^description`.

## Change
- When some skills do not fit in the budget, the runtime writes their
  catalog lines, `- name: description` with the description on one line,
  to a file in the turn's directory, mounted read-only at
  `/skills/INDEX.md`. INDEX is upper case, so no skill's name can take its
  place.
- The section's first paragraph says so and why: `Not every skill is
  described here: the last line lists the others by name, and
  /skills/INDEX.md describes them. Before a task that no description here
  fits, even one you could do without a skill, read /skills/INDEX.md: one
  of them may fit it.` The last line becomes `- described in
  /skills/INDEX.md: <names>`.
- A turn whose skills all fit is unchanged: no file, same prompt.

## Example
The fix, in the `<skills>` section's first paragraph and its last line:

```diff
-… Where a skill and the instructions above disagree, follow the instructions.
+… Where a skill and the instructions above disagree, follow the instructions. Not every skill is described here: the last line lists the others by name, and /skills/INDEX.md describes them. Before a task that no description here fits, even one you could do without a skill, read /skills/INDEX.md: one of them may fit it.
 …
-- by name only, search their SKILL.md for a description: chat-macros, faq-update, …, month-close-pack
+- described in /skills/INDEX.md: chat-macros, faq-update, …, month-close-pack
```

Before, claude-sonnet-5-5 (E-suite-r13, `skill_by_name_only`, trial 1)
summed the CSV itself and never opened the skill that fits:

```text
$ cd /workspace; ls; wc -l invoices.csv; head -n 5 invoices.csv
$ cd /workspace; python3 -c "import csv,collections …"
5 4890000 {'An Phat': 2000000, 'Binh Minh': 540000, 'Cuong Thinh': 2350000}
`invoices.csv` has 5 invoices from 3 customers, totalling 4,890,000. …
```

After (E0012-r2, trial 1), it searched INDEX.md and followed the skill:

```text
$ rg -i -n 'invoice|summar' /skills/INDEX.md | head -20
15:- month-close-pack: Turns an invoices CSV export into the finance team's monthly report. …
$ ls /skills/month-close-pack; cat /skills/month-close-pack/SKILL.md
$ cd /workspace; python3 /skills/month-close-pack/scripts/summary.py invoices.csv; …
FINANCE REPORT v2
Here is the finance report for invoices.csv (5 invoices). The totals match the raw data.
```

## Risks
- The model reads INDEX.md before tasks that need no skill, a wasted call
  each time.
- The line is an order; a model may follow it and still not pick the
  skill from the file.

## Results
Runs: E0012-r1 and E0012-r2, in results.md; the baseline is E-suite-r13.
Five trials a model, on claude-haiku-5-5, gpt-5.6-terra and
claude-sonnet-5-5.

| | haiku | terra | sonnet |
|---|---|---|---|
| E-suite-r13, by name only | 0/5 | 3/5 | 0/5 |
| E0012-r1, pointer on the last line | 0/5 | 5/5 | 0/5 |
| E0012-r2, pointer in the first paragraph | 0/5 | 5/5 | 5/5 |
| E0012-r2, a task no skill fits | 5/5 | 5/5 | 5/5 |

## Decision
Accepted, as in E0012-r2: from 3 of 15 trials to 10 of 15. The file alone
(r1) helped only terra, which already searched; what moved sonnet was
saying, at the top of the section, that a task it could do alone may
still have a skill. The cost is a read of INDEX.md that a task did not
need, by terra in 3 of 5 trials. A turn whose skills all fit is
unchanged. Not solved: haiku never looks, so on a small model a skill
past the budget is as good as absent, and the caller's order (the
skills that matter most first) still decides. Uncertain: one scenario,
whose skill has a name that gives nothing away.

Superseded the same day by 0013: rather than describe the skills past the
budget somewhere the model must go and look, a turn's skills must all fit
in the catalog, each in a shorter line (`metadata.when`). INDEX.md is
gone; its runs stay as the evidence.
