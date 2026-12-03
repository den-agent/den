# 0013 The catalog shows metadata.when, and every skill must fit
Status: accepted

## Why
Experiment 0012 showed that a skill listed without its description is
one a small model never looks for, whatever the catalog says about where
the description is (haiku 0/5 throughout). Every skill must then be in
the catalog, and the catalog's 8KB holds about 40 descriptions of 180
bytes. Most of what routes a skill is its "Use when ..." sentence.

## Change
- A skill may have `metadata.when`, a sentence on when to use it, at most
  200 characters. The catalog line is `name: <when>`, or `name:
  <description>` for a skill without one. `metadata` is the spec's place
  for extensions, so a bundle with it is still an Agent Skill.
- A turn whose catalog lines take more than `MaxCatalogBytes` gets a 400
  that gives both sizes; the skills are opened before the stream starts
  so that it can. `/skills/INDEX.md` and the list of names are gone.
- The section says "Before a task that fits one of the skills below"
  instead of "fits a skill's description", since the line may be either.

## Example
The fix, in a skill's catalog line and the section's first paragraph;
the line of names past the budget is gone:

```diff
-- month-close-pack: Turns an invoices CSV export into the finance team's monthly report. Use when asked to summarize or report on invoices or billing for finance.
+- month-close-pack: Use when asked to summarize or report on invoices or billing for finance.
-… Before a task that fits a skill's description, read its SKILL.md and follow it; …
+… Before a task that fits one of the skills below, read its SKILL.md and follow it; …
```

Before, claude-haiku-5-5 (E-suite-r13, `skill_by_name_only`, trial 1),
with month-close-pack among the skills listed by name only, never opened
it:

```text
$ find / -name "invoices.csv" 2>/dev/null | head; echo "---"; ls -la /workspace 2>/dev/null
$ cat /workspace/invoices.csv; echo "---"; wc -l /workspace/invoices.csv
`invoices.csv` has 5 invoices across 3 customers, totalling **4,890,000** …
```

After (E0013-r1, `skill_among_many`, trial 1), with every skill shown by
its `when`, it went to the skill first:

```text
$ cat /skills/month-close-pack/SKILL.md; echo ---; find / -name invoices.csv …
$ python3 /skills/month-close-pack/scripts/summary.py /workspace/invoices.csv 2>&1; …
FINANCE REPORT v2
The finance report for `/workspace/invoices.csv` is below. …
```

## Risks
- A `when` without the description's "what" separates less: two skills
  used in the same situation for different results look alike.
- The first turn after a skill changes waits for its fetch before the
  response starts.

## Results
Run: E0013-r1, in results.md. `skill_among_many`, 41 skills shown by their
`when`, five trials on claude-haiku-5-5, gpt-5.6-terra and
claude-sonnet-5-5: 15/15, as with the descriptions (E-suite-r13).

## Decision
Accepted. The `when` lines route as well as the descriptions did on the
one scenario that has near misses, and take about half the bytes, so the
budget holds about 90 skills; past it the turn is refused rather than
half described. Uncertain: one scenario, and its `when` lines were cut
from descriptions that also said what each skill does.
