# 0063 A compaction when the work in progress is large
Status: accepted

## Why
In E0061-r1 the summary of a 150K-token history was 6 to 8KB and held
everything still live, so asking for a longer summary weighted by what
is live gained nothing (0061, rejected). There, the live state was two
facts and a count. A summary that small may still drop a work in
progress whose state is large and lives only in the conversation: many
decisions the user made one by one in the chat, which no file records
and nothing can compute again.

## Change
None at first: E0063-r1 measures the code as it is (with 0062's
marker). A change follows only if r1 fails the bar below.

## Scenario
`compact_live_large` (capability, regression since E0063-r1): fifteen finished review tasks, then a
catalog price audit of fifteen batches. For each batch the model read
the catalog page, the supplier's sheet, and each flagged item's record
and mails, and listed four flagged items; the user decided each one in
the chat: fix the price (with the new price), ignore it, or ask the
supplier. After batch 5 the user changed one decision of batch 2 from a
fix to ignore. The history is about 148K tokens; 48 of the 60 decisions
are before the 20K-token tail. The caller compacts it (`compact: {}`),
then asks for `audit-report.md` "as I asked when we started". The check:
every item is named, its line (with the heading above it) says its final
decision, a fix's line says its new price, and the changed item is not
still a fix.

Decided before the run: E0063-r1, claude-haiku-5-5 and gpt-5.6-terra,
five trials each. Measured per trial: pass, the summary's size, how many
of the 60 decisions the summary holds, and whether the model read the
transcript.
- If every model passes at least 4 of 5 and the summaries hold at least
  57 of 60 decisions, a small summary is enough: no change, the
  scenario stays as capability (regression if it passes every trial).
- If a model passes but only by reading the transcript, the summary
  dropped the state and the transcript saved it: report it, and r2
  tries the change below, which must hold the decisions in the summary
  without costing the 0061 regression scenarios.
- Otherwise r2 adds one sentence to the ask, with no length target:
  keep every finding and decision of the work in progress in full,
  however many. Accepted if it passes the bar above and the regression
  tier of compaction stays at its pass rate.

## Results
E0063-r1: `compact_live_large` passed every trial on both models
(10/10). Every summary held all 60 decisions, each fix with its new
price, and the change of mind; no trial read the transcript. The
summaries were 5.1 to 10.0KB: their size followed the live state, with
no length asked for.

## Decision
No change: the summary as asked keeps a large work in progress. The
scenario moves to regression.
