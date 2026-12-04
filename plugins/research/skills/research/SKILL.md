---
name: research
description: Researches a question across papers, web pages and the data the turn can reach, and writes a report with a cited source for every claim. Use when asked to research a topic, to find what studies or sources say, or for a report with sources.
metadata:
  requires: fetch pdftotext
---
# Research

## 1. Plan

If the user has not approved a plan for this question, answer with one: the topics you will look into, where you will search for each, and what the report will hold. Stop there; the user says to start or what to change. If the user asked you to start without a plan, start.

## 2. Find sources

- Papers: search OpenAlex with `fetch "https://api.openalex.org/works?search=<words>"`. A result gives the paper's DOI and, when there is one, a link to its full text (`open_access.oa_url`).
- Other pages: the web search source, if the turn has one.
- The organisation's own data and documents: the turn's other sources, if any.
- Prefer the primary source (the paper, the data) over a page that reports on it. Note each source's date and what it is (an experiment, a survey, an article).
- A source counts only once a command of this turn has read it. A paper or a figure you remember is not a source: find it and read it, or leave it out.

## 3. Read

Download every source the plan needs before you read any: into sources/ (`fetch -o sources/<name>.pdf <url>` for a PDF, then `pdftotext -layout` on it; `fetch <url> > sources/<name>.md` for a page). Then read each one, the parts that bear on the plan's topics. Do not stop at the first source that answers: a later one can disagree.

When there are many sources, or long ones, and the turn offers `agent-run`, you may give each source to its own subagent: a task that names the file, lists the plan's topics, and says to report what the source finds on each one, each finding with a passage copied word for word from the source, and the source's title, year, and DOI or URL. A subagent cannot reach the internet: it reads the files you downloaded.

Work out figures from data with code, in one place, not split across subagents: a total or a join does not survive being summarised in parts.

## 4. Write the report

Answer with the report, in Markdown, in the user's language, one section per topic of the plan. Every number and finding cites its source with a footnote: `[^n]` after the claim, and its definition is `[^n]: <title>, <year>. <DOI or URL> — "<a passage copied word for word from the source that says it>"`. Copy the passage from what you read, in the source's language; do not reword it. For a figure you worked out from data, the footnote names the source and the query or file, and the passage is the rows or values it came from. Where sources disagree, say so and cite each. Say what a source is, or how old, when that changes how much it counts.
