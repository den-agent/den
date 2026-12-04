# 0075 A research skill: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0075-r1 | 2026-12-04 | the three arms, on a web whose hosts end in .example | uncommitted, branch `research` on 08477c7 | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 trials | `^research_` (3) | 14/45; not a measure of the skill: the GPT models took the sources for placeholders |
| E0075-r2 | 2026-12-04 | the three arms, on a web that looks real | uncommitted, branch `research` on 08477c7 | claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna; 5 trials | `^research_` (3) | alone 10/15, subagent 14/15 (subagents started in 6 of 15), claim_first 9/15 |

## E0075-r1

```
scenario              claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
research_alone        2/5               0/5            0/5
research_subagent     5/5               0/5            1/5
research_claim_first  5/5               0/5            1/5
```

The scenario was at fault, not the arms. Its hosts ended in `.example`
(`journals.jeca-press.example`, `retailwatch-asia.example`), its search
API listed the same four papers for any query, with an `abstract` field
OpenAlex does not have, and each PDF was one page. gpt-5.6-terra and
gpt-6-luna said so in the transcripts ("domains use the reserved
.example top-level domain. Those are non-existent placeholder sources",
"the downloaded PDFs were only one-page stubs") and set the sources
aside: terra downloaded a paper's PDF in 3 of 15 trials, and its jq
asked for OpenAlex's `abstract_inverted_index`, which was not there.

What terra did then is a finding of its own: in 9 of 15 trials it cited
real papers it knows (Lewis, Singh and Fay, 2006, among them) that no
command of the turn read. It did not know their DOIs: its commands tried
about twenty for that one paper (10.1287/mksc.1050.0130 to .0180), none
of which the web answered, and the reports gave whichever it last tried,
with passages that are its own words in quotes. The check caught each.

Two of haiku's failures were the check's: footnotes that point to
another one ("Tran Minh Chau et al., 2025 (as in [^1])", "Same study")
with a passage that is in that source. Its other failures: a footnote
quoting the Thai paper's abstract from the search API's answer without
fetching the paper (the passage is in it).

Changed for r2: hosts with ordinary names (served only by the eval's
proxy), a search API that answers as OpenAlex does
(`abstract_inverted_index`, `/works/<id>`, a DOI filter) and lists only
the works a query's words match, PDFs of several pages with the
sections a paper has; and the check: a footnote may name its source by
another footnote, by "same study", or by its first author's name, and a
passage quoted from a paper's abstract counts as read when the turn
fetched the search API.

## E0075-r2

```
scenario              claude-haiku-5-5  gpt-5.6-terra  gpt-6-luna
research_alone        5/5               3/5            2/5
research_subagent     5/5               4/5            5/5
research_claim_first  5/5               2/5            2/5
```

Seconds a trial, on average: haiku 25, 35, 23; terra 202, 210, 217;
luna 31, 32, 26 (alone, subagent, claim_first).

The subagent arm did best, but mostly without subagents: the models
started any in 6 of its 15 trials (haiku 1, terra 5, luna 0), although
the skill says to give each source to its own subagent. With three
papers of two or three pages, haiku and luna downloaded them all and
read them themselves. What the arm changed for luna (2/5 to 5/5) is the
order its step sets: download every source first, then read. In the
other two arms luna mostly downloaded and read the Vietnamese paper,
then wrote: 4 of its 6 failures there leave the Thai study out, one
gives no figure for abandonment, and one read no paper at all. terra, the one model that did use subagents, went from
3/5 to 4/5, and was not faster for it.

Passages were faithful when the source was read: one passage of all the
footnotes in 45 reports is not in its source (terra, alone, trial 3:
the Vietnamese paper's limitations quoted as the Thai paper's). So the
footnotes' place had nothing to fix here: first 10/15, last 9/15, and
no failure of either arm is a passage made to fit a claim.

terra still cited Lewis, Singh and Fay (2006) from memory in 3 trials
(subagent 2, claim_first 1 and 3), with a DOI no command reached
(.0150, .0147, .0120): OpenAlex here did not list it, and terra wrote
it in anyway. The check, as the caller's would, caught each.

Not checked, read in the reports: no report gave the industry
article's 20 percent as a finding (one luna report, which read no
paper, called it an unverified claim and said it could not answer), and
none gave the 2019 survey as current evidence (haiku named it only to
say it was not used, or as older and weaker). One haiku report noticed
that the three papers share an introduction and a reference list, which
the scenario's papers do: a flaw of the web, to fix if it is run again.
