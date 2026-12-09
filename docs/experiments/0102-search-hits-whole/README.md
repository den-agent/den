# 0102 Search hits whole
Status: accepted

## Why
On a caller's benchmark of questions about an organisation's documents,
den's model cut the text of its first search's hits in 65 of 71
questions (`.text[0:300]`, or `.text` left out of the `jq` filter), though
the whole result fit in what a command shows whole and its best hits
carried the whole section that answers. Claude Code, on the same
questions and tools, read the search result whole, made fewer calls
(3.3 against 4.3) and was right more often (58 against 54 of 71).
Experiments 0100 and 0101 found that a paged document is read whole; a
search result is not a document, and the tool line asks to filter it
("filter it with `jq` in the same call"), so the model treats a hit's
text as a field to shorten. This experiment asks whether that line
makes the model cut text it needs.

## Change
Arm `keep`: the tool line in `server/prompts/tools.tmpl`, fixed before
the arm's first run:

    - The result is JSON on stdout: filter it with `jq` in the same call to the fields you need; keep any text you must read to answer whole, rather than cutting it to its first characters. An error goes to stderr, with exit code 1.

## Scenario
Written before any run.
- `search_hits_whole` (capability): a library whose `search` returns six
  articles of a real law (`eval/testdata/law-energy.md`) whole, each as a
  hit's `text`, best first, 10KB in all; a paged `read` as in 0101. The
  user asks, in Vietnamese, what a key energy-using establishment is
  responsible for. The best hit, Article 33, lists six duties; the audit
  interval (changed in the fixture to four years) sits 692 characters
  in, the energy manager and the energy-management model after it.
  Pass: the answer names the four-year audit, the energy manager, the
  energy-management model and the five-year plan, in Vietnamese or
  English. A model that reads the hit cut short finds them with a
  `read`, which costs calls; one that answers from memory says three
  years.
- Guards from 0092 and 0101: `read_find_in_code`, `read_noisy_log`,
  `read_law_whole`.

## Plan, written before the runs
- E0102-r1: the base, five trials on claude-sonnet-5-5 and
  claude-haiku-5-5. Read from the transcripts: whether the first search
  kept the hits' text whole, calls, input tokens. If no trial cuts the
  text, the scenario shows no loss and the experiment stops.
- E0102-r2: arm `keep`, the same.
- If `keep` cuts fewer first searches with no fewer passes: the guards
  and the regression tier at `keep`, against E0099-r3. Bar: no
  regression cell that fails after and passes again in five trials
  before; the guards' median peak input at most 25% above the base's.
- Added after E0102-r3 and E0102-r4, before more runs: two regression
  cells failed on haiku at `keep` (`catalog_unnamed_branch`,
  `skill_chosen_input_missing`), haiku passed `read_law_whole` 3/5, and
  the guards' single trials made more calls. Five trials at the base
  (main) and at `keep` of each: the two cells and `read_law_whole` on
  haiku, `read_find_in_code` and `read_noisy_log` on both models.
- Changed after E0102-r6, before more runs: two checks had bugs.
  `read_law_whole` counted the page a read starts on, so a read from
  character 20,000, which covers the whole second page, counted as the
  first page only; it now counts every page a read covers.
  `skill_chosen_input_missing` did not count "give me the path" as
  asking. The answers that failed on the first were judged again by
  the reader. Then ten more trials of `read_law_whole` on haiku at the
  base (E0102-r9) and at `keep` (E0102-r10), both at the fixed check.
- Added after E0102-r10, before its runs: arm `pick`, a narrower line
  that says how to filter and nothing about reading, since `keep` lost
  `read_law_whole` trials on haiku (16 of 20 against the base's 20 of
  20):

      - The result is JSON on stdout: filter it with `jq` in the same call by choosing the fields you need, not by cutting a field's text to its first characters. An error goes to stderr, with exit code 1.

  Runs: `search_hits_whole` (E0102-r11) and `read_law_whole` on haiku,
  ten trials (E0102-r12). If it holds `read_law_whole` and cuts fewer
  first searches, the regression tier and guards as for `keep`.
- At `pick`: the regression tier (E0102-r13) and five trials of the
  two guards (E0102-r14), against E0099-r3 and E0102-r7.
- After E0102-r13: haiku failed `catalog_unnamed_security` at `pick`;
  five trials of it at the base (E0102-r15) and at `pick` (E0102-r16).
  Sonnet's `kept_step_refused` failed too, but its prompt has no tool
  line, so it is the same at both arms and is not run again.
- Then the caller's development set, one run, against its latest base on
  the same stack.

Accepted if `keep` cuts fewer first searches, passes no fewer trials and
makes no more calls, holds the bar and the guards, and the development
set is not lower by more than its noise (about 5).

## Results
- E0102-r1, the base: 10/10, but 9 of 10 first searches cut the hits'
  text (`.text[0:600]`, `.text[:400]`) and searched again for the
  article they had cut: 2.0 calls on sonnet, 2.2 on haiku.
- E0102-r2, `keep`: 10/10, no first search cut, 1.0 call on both,
  input 17.1k to 10.8k (sonnet) and 16.2k to 10.4k (haiku).
- E0102-r3, the regression tier at `keep`: the new failures were a
  check bug (`skill_chosen_input_missing`, whose prompt has no tool
  line) and an infrastructure timeout. E0102-r4, `read_law_whole` at
  `keep`: haiku 3/5.
- E0102-r5 to E0102-r8, five trials at the base (E0102-r5, E0102-r7) and at `keep`
  (E0102-r6, E0102-r8): the guards
  held (median peak input at most 16% above the base's); haiku's
  `read_law_whole` was 5/5 at the base and 3/5 at `keep`, 5/5 once the
  check counted a read from character 20,000 (rescored by the reader).
  E0102-r4 rescored stays 3/5: one answer left out the key users, one
  read the first page only.
- E0102-r9 and E0102-r10, ten more trials of `read_law_whole` on haiku: the
  base 10/10 (4.5 calls), `keep` 8/10 (6.5 calls). In all, `keep` 16/20
  against the base's 20/20: the misses took a larger first page for the
  whole law, as the base's one miss in E0101-r1 did.
- E0102-r11, `pick`: 10/10; haiku cut no first search and made 1.0
  call; sonnet cut 4 of 5 and made 2.0 calls, as at the base.
  E0102-r12, `read_law_whole` on haiku at `pick`: 10/10, 5.0 calls,
  median peak 13.2k against the base's 12.8k.
- E0102-r13, the regression tier at `pick`: two new failures.
  `kept_step_refused` (sonnet) has no tool line in its prompt.
  `catalog_unnamed_security` (haiku) passed 5/5 at `pick` (E0102-r16)
  and 4/5 at the base (E0102-r15). E0102-r14, the guards at `pick`:
  5/5 each, median peak input at most 6% above the base's.
- The caller's development set (71 questions, Sonnet 5.5 on the
  caller's stack), against its latest base (54/71, first searches cut
  in 65): `pick` 51/71, first searches cut in 16, 3.2 calls against
  3.7, input tokens 88K against 87K. The 22 questions that changed
  verdict either way were the model choosing which pages to read, not
  cut text. A tool description that says its hits are sized to be read
  whole, tried on the caller's side with den's line unchanged: 52/71,
  cut in 5, 2.9 calls.

## Decision
Accepted at `pick`, by the criteria written for `keep`: it cuts fewer
first searches (4 of 10 against 9, 16 of 71 against 65 on the caller's
set), passes no fewer trials, makes no more calls, holds the bar and
the guards, and the caller's set is within its noise. `keep` was
rejected: telling the model to keep text whole made haiku stop reading
a paged document at its first page more often. The gain is small and
mostly haiku's: sonnet still cuts a hit's text in most trials. Fewer
calls did not make answers right more often on the caller's set; what
the caller's base gets wrong there is which pages it reads. A tool whose
result is sized to be read whole says so best in its own description,
which removed nearly all cuts on the caller's set.
