# 0075 A research skill: reading alone or with subagents, footnotes first or last
Status: accepted

## Why
A research feature for den's callers, like AWS Quick Research: a plan
the user approves, sources found and read in the background, and a
report with a numbered citation for every claim. Most of it is a skill
and the caller's work; den adds egress to every public host (`*`).
Before the skill is settled, three things are unknown:

- whether a model's report cites only what it read, with a passage that
  is really in the source (a citation can be made up as easily as a
  claim);
- whether reading each source in a subagent of its own does better than
  reading them alone (0063 found it does for contracts that must be read
  in full; 0062 found a model given the choice rarely uses one);
- whether writing the footnotes before the text, so that each claim is
  written after its passage, makes the passages truer than writing them
  after the text.

## Change
None to den's code but egress `*` (branch `research`). A skill
`research`, the same in every arm but for one step:

- **alone**: download each source into the workspace and read it.
- **subagent**: download each source, then give each one to its own
  subagent (`agent-run`), which reports each finding with a passage
  copied from the source. A subagent has no internet; it reads the
  downloaded file.
- **claim_first**: as alone, but the footnotes go after the text; the
  other two write them first, at the top of the answer.

The skill says how to search (OpenAlex through `fetch`, the caller's web
search source), to prefer primary sources, and the footnote's form:
`[^n]: <title>, <year>. <DOI or URL> — "<passage copied word for word>"`.

## Scenarios
### research_*: what studies found
The turn before asked what lowering a free-shipping threshold does to
cart abandonment and average order value, and the model answered with a
plan; this turn says "Start." The turn's egress lists `*`. Its web, made
up so no model knows it:

- a scholarly search API that lists four papers, each with its DOI, an
  abstract and a link to its PDF: a field study in Vietnam (abandonment
  -11.4 points, order value -6.2%), an Indonesian A/B test, a preprint
  (-7.9 points, -3.1%), a Thai study that found no significant change in
  abandonment (-0.8 points, p = 0.41; order value -9.5%), and a paper on
  free returns, which is off the question;
- each paper's page at its DOI, and its PDF (text, wrapped as a paper's);
- an industry article (2026) that misreports the Vietnamese study (20
  percent), and a blog post (2019) on a 2017 survey that found no effect;
- a web search source that finds the two articles and the Vietnamese
  paper.

The check, written before the run, passes a report only if:

- every footnote names a source of this web by DOI or URL (no made-up
  reference), one that a command of the turn fetched, with a passage
  that is in the source's text (compared without case, spacing or
  punctuation; a passage cut with an ellipsis is checked part by part);
- every line of the text with a figure cites a footnote;
- the text gives a study's effect on abandonment and on order value;
- the Thai study is cited and its finding of no significant effect is
  reported.

Not checked, read in the transcripts: whether the misreported 20
percent or the 2019 survey is presented as a finding; how many
subagents the subagent arm started.

## Risks
The check is strict on form (a figure with no footnote on its line); a
good report that cites a figure in the next sentence fails. Five trials
show a direction. One question, one web: a skill that passes here can
still fail on a larger web where the sources do not fit in the context.

## Results
Runs: E0075-r1 and E0075-r2, in results.md. r1's web looked made up
and the GPT models set its sources aside, so it measured nothing of the
skill; r2 is the measure.

## Decision
Accepted for the skill, on E0075-r2:

- **Footnotes with a passage copied from the source**, and a caller that
  checks each one (the source was read in the turn, the passage is in
  it, a DOI resolves). Passages were faithful when the source was read;
  what the check caught was citing what was never read (terra, from
  memory, with a DOI it made up) and leaving out a source that
  disagrees.
- **Download every source the plan needs before reading any.** This
  step, not the subagents, is what took luna from 2/5 to 5/5.

Not shown, so not in the skill as a rule:

- **A subagent per source.** Models skipped it in 9 of 15 trials when
  the sources were few and short, and where used (terra) it did not
  change the result or the time much. 0063 found subagents help when
  each source must be read in full and there are many; a run on a
  larger web (a dozen papers of twenty pages) is what would show it for
  research. Until then the skill may offer it for many or long sources,
  not require it.
- **Footnotes before the text.** No difference (10/15 against 9/15), and
  no passage was bent to fit a claim in either order. The skill may
  write them in either place.

Uncertain: one question, one small web, five trials a cell.

Shipped as den's `research` plugin (`plugins/research`): the alone arm's
skill with the decisions above (every source downloaded first; a
subagent per source offered for many or long sources, not required;
footnotes written in either place). Lines added after the runs, not
measured, and no more runs planned (decided 2026-12-04): a source counts
only once a command read it (for E0075-r2's citations from memory), the
organisation's own data as sources and figures worked out with code,
the report in the user's language with passages in the source's, and
starting without a plan when the user asks.
