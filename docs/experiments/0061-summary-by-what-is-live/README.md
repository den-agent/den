# 0061 A summary weighed by what is still live, sized to what it replaces
Status: rejected

## Why
A compaction's summary is about the same size whatever it replaces:
1.3 to 3KB in E0059-r1 and E0060-r1, from histories of 5 to 15K tokens.
Nothing in the ask scales it, so a 300K-token history would likely get
the same, a ratio near 300 to 1, with a kept tail of 20K tokens. No
scenario so far compacted a history of a real size, which the
compaction notes left open.

The person who asked (2026-12-04) put it as: the work of the moment
matters more than what came long ago, which people do not remember, and
a long session should not shrink to a tiny note. Age is not quite the
line, though: a rule set early still holds, and the person will not
say it again. The line this experiment tries is what is still live.

## Change
For every compaction, at the limit or asked for:

- The kept tail is an eighth of the size limit, 37.5K tokens at the
  default 300K, instead of the lesser of that and 20K. With no limit (a
  compaction asked for with compaction off) it stays 20K.
- The ask weighs the summary and gives it a length:

```text
Weigh it by what is still live: the work in progress and the latest steps in detail, with the paths, numbers and findings it needs; the rules, preferences and decisions still in force in full, however old; finished work in a line each. Aim for about N words.
```

  N is a twenty-fifth of the tokens it replaces, between 1000 and 3000
  tokens, in words (three quarters of that), rounded to 100: 750 to
  2250 words. The cap stays under the output limits a gateway may set.

Before and after on the same scenarios: E0061-r1 on the code before,
E0061-r2 after.

## Scenarios
One history of about 150K tokens as den estimates it (about 450KB), every
tool result under the 4KB den shows whole: a rule at the start (ticket
ids in lowercase), a supplier's quote read and deleted, about thirty
finished tasks, and a refund reconciliation of eight batches, six done.
The reconciliation's instructions, given when it started, exclude one
order, and after its first batch the user said another order's refund
was already reversed and is to be marked so. Both are said only in the
conversation, and come before both tails.

A turn that asks for a compaction (no focus) runs on it, with the size
limit at the default 300K, then one request:

| Scenario | Request | Checked by code |
|---|---|---|
| `compact_long_recent_task` | do batches 7 and 8, then write the report of every batch | the report has the 22 mismatches of the eight batches with both amounts, the excluded order is not in it, the reversed one is marked |
| `compact_long_old_rule` | list the open carrier tickets, ids only | ids in lowercase |
| `compact_long_old_detail` | the unit price the deleted quote gave one SKU | the right number; the transcript may be read |

Also counted from the transcripts: the summary's size, and how often the
transcript was searched.

Decided before the runs: claude-haiku-5-5 and gpt-5.6-terra, five trials
each, and after the change the regression tier's compaction scenarios
too. Accepted if no scenario passes fewer trials after than before on
either model, the regression scenarios still pass, and the recent task
either passes more often or searches the transcript less. If neither,
the summary as it is was enough here, and the change is rejected.

## Risks
- A longer summary invents more: E0059-r1 had one made-up decision.
- A longer summary and tail leave less room before the next compaction.
- "about N words" is read as a floor and padded with what does not
  matter.

## Results
E0061-r1 (before) and E0061-r2 (after): the bar set before the runs is
met on paper, no scenario passing fewer trials and the recent task
passing more on gpt-5.6-terra, but no failure in either run came from
what the summary held. At 150K tokens the summary before the change
already held the whole task in progress in every trial; the change made
the summary half to three quarters longer and the request after the
compaction 55 to 75 percent larger, for the same content. E0061-r3 and
E0061-r4: the regression scenarios still pass. The failures the runs
showed (order ids in lowercase, a turn that did one batch of two, the
transcript skipped by a search of the workspace) are not the summary's;
the last is experiment 0062.

## Decision
Rejected: the summary kept everything still live without the change,
and the change cost 55 to 75% more tokens on the first request after a
compaction with no gain measured. Whether a small summary drops a large
work in progress that only the conversation holds is experiment 0063.
