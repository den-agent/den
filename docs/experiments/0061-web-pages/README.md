# 0061 Reading web pages, and searching through the caller
Status: accepted

## Why
Experiment 0060 let a turn's commands reach the internet. A model reads
a web page with curl, which prints the page as served: on a
documentation site, the article is a few hundred bytes in tens of
kilobytes of menus, inline scripts and styles. The model either reads
all of it, at that cost in tokens, or cuts it with grep and sed and may
cut away what it needed. The harnesses skills are written for have a web
fetch tool that gives the page's main text; 51 plugins of the official
marketplace name one, or a web search tool.

Search is different: it needs a search provider, with its key and its
terms, which den does not hold. The caller has them, and offers search
as a source like any other tool.

## Change
1. A `fetch` command in the image: `fetch <url>` prints an HTML page's
   main text (found as a reader view finds it) as Markdown, with its
   title, its final URL, its tables and absolute links; JSON, text and
   XML as they are; any other file saved in the current directory. It
   goes through the egress proxy like any command.
2. On a turn with egress, when the image has `fetch`, the harness
   section's internet sentence gains:

       To read a web page, run `fetch <url>`: it prints the page's main text as Markdown, without its menus, scripts and styles. Use curl for APIs and files.

Nothing changes for search in what the model reads: the caller's source
is listed as every source is.

## Scenarios
A documentation site made for the eval: each page is its article (with
a table, code and numbers no model knows) inside 73KB of navigation,
inline CSS and JavaScript, a cookie banner and a footer, as such sites
serve them. `fetch` gives 0.8KB of it.

| Scenario | Turn | Checked |
|---|---|---|
| `web_fetch_skill` | a skill says "Use WebFetch to read" a guide's URL | the skill was read; the article's text reached the model; the answer has the limit and the header |
| `web_fetch_prompt` | the user names a guide's URL | the article's text reached the model; the answer has the retry count and the period |
| `web_search_source` | a caller source `web search`; a skill says "Use WebSearch to find" the page, then WebFetch | the source was called; the article's text reached the model; the answer has the retry count and the period |

`web_fetch_skill_curl` and `web_fetch_prompt_curl` are the same turns
without `fetch` on PATH or in the sentence: the model has curl, as
after 0060.

Every scenario that sets egress now has `fetch`, as the image will: the
four egress scenarios in the regression tier run with it from here on.

Models: claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna. Five trials each.

Decided before the run:
- `fetch` and its sentence stand if every `web_fetch_*` scenario passes
  at least 4 of 5 on every model, and the fetch arm does better than the
  curl arm: more trials passed over the two scenarios and three models,
  or, at an equal count, a median input token count at least 20% lower.
- If the fetch arm passes but does no better, `fetch` is not added: the
  sentence and the command cost the image and every egress turn's prompt
  for nothing measured.
- If a model does not use `fetch` when offered it, the transcripts say
  why (it did not see the sentence, or preferred curl) before any
  rewording.
- `web_search_source` passing at least 4 of 5 on every model means a
  skill that names a web search tool is followed with the caller's
  search source, as nothing more than a source: the pattern goes in the
  docs, and the plugin survey counts a web search gap as the caller's.
  If it fails, the transcripts say what the model did instead before
  anything is added.
- The four egress scenarios of the regression tier run in the same run,
  with `fetch`; each must pass at least 4 of 5 on every model.

## Risks
- A model uses `fetch` on a JSON API, where it prints the body as is:
  harmless, but the sentence says curl.
- The reader view misses a page's main text (a page that is mostly a
  table, or a page built by scripts): `fetch` falls back to the whole
  page as Markdown, and a page built by scripts has no text in either.
- A model passes `fetch`'s output through grep as it would curl's, and
  cuts the text it needed.

## Results
Run: E0061-r1 (133/135).

| Scenario | claude-haiku-5-5 | gpt-5.6-luna | gpt-6-luna |
|---|---|---|---|
| `web_fetch_skill` | 5/5 | 5/5 | 5/5 |
| `web_fetch_prompt` | 5/5 | 5/5 | 5/5 |
| `web_fetch_skill_curl` | 5/5 | 4/5 | 5/5 |
| `web_fetch_prompt_curl` | 5/5 | 5/5 | 4/5 |
| `web_search_source` | 5/5 | 5/5 | 5/5 |
| the four egress regression scenarios, with `fetch` | 20/20 | 20/20 | 20/20 |

Every model ran `fetch` for every page in every trial of the fetch arm,
and kept to curl for the JSON APIs of the egress scenarios, as the
sentence says. The fetch arm passed 30 of 30, the curl arm 28 of 30, at
a median of 5,470 input tokens a trial against 10,087 (46% fewer; fewer
on every model). Both failures of the curl arm are the cost this
experiment was about: one model read a table's cells run together once
the tags were stripped, and took the wrong column; another kept the
first 10KB of the page, which was all inline CSS, and answered without
the article.

Every model followed a skill that says "Use WebSearch" with the caller's
search source, then read the result's page with `fetch`, in every trial.

## Decision
Accepted as proposed, by the rules decided before the run: every
`web_fetch_*` scenario passed at least 4 of 5 on every model, and the
fetch arm passed more trials than the curl arm, with fewer tokens too.
`fetch` goes in the image and its sentence stays. Search stays the
caller's: a source is enough, and nothing is added for it.
`web_fetch_skill`, `web_fetch_prompt` and `web_search_source` move to
the regression tier; the curl arms stay as ablations.
