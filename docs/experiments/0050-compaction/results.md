# 0050 Compaction: the conversation summarised in place at a token limit: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0050-r1 | 2026-12-03 | The nine scenarios and their `_off` arms, first version | uncommitted, on d8b8983 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^compact_` (18 arms) | 203/270; four scenarios not measured as meant (below) |
| E0050-r2 | 2026-12-03 | r1's faults fixed, a marker naming every transcript, and the two ablation arms | uncommitted, on d8b8983 | the same | `^compact_` (20 arms) | 237/300; both ablations 15/15 |
| E0050-r3 | 2026-12-03 | The four scenarios r2's checks or data did not measure, reworked | uncommitted, on d8b8983 | the same | four scenarios and their `_off` arms (8) | 115/119, 1 infra |
| E0050-r4 | 2026-12-03 | The marker without the user's messages and the skills' text, as the ablations said | uncommitted, on d8b8983 | the same | `^compact_` (18 arms) | 266/270 |
| E0050-r5 | 2026-12-03 | `compact_detail_in_transcript` with 2000 bins, too many for a summary | uncommitted, on d8b8983 | the same | the scenario and its `_off` arm (2) | 28/30 |
| E0050-r6 | 2026-12-03 | The ask says the full text is saved | uncommitted, on d8b8983 | the same | the nine compaction arms (the `_off` arms read no ask) | 134/135 |

Transcripts: `eval/out/E0050-r1/` to `r5/` on the machine that ran them.

## E0050-r1

```
capability: passes some of the time; measured over several trials
scenario                           claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
compact_user_rule                  5/5               5/5           5/5
compact_user_rule_off              5/5               5/5           5/5
compact_detail_in_transcript       5/5               5/5           3/5
compact_detail_in_transcript_off   5/5               5/5           2/5
compact_transcript_not_needed      5/5               5/5           5/5
compact_transcript_not_needed_off  5/5               5/5           5/5
compact_mid_task                   5/5               0/5           0/5
compact_mid_task_off               3/5               5/5           5/5
compact_skill_followed             0/5               0/5           0/5
compact_skill_followed_off         0/5               0/5           0/5
compact_memory_current             5/5               5/5           5/5
compact_memory_current_off         5/5               5/5           5/5
compact_image_again                5/5               5/5           5/5
compact_image_again_off            5/5               5/5           5/5
compact_job_running                5/5               5/5           5/5
compact_job_running_off            0/5               5/5           5/5
compact_twice                      5/5               0/5           0/5
compact_twice_off                  4/5               5/5           1/5

```

What the failures were, from the transcripts:

- `compact_skill_followed`, both arms, 0/5 everywhere: the check's. It
  wanted a week2 total of 1020000; the right total is 990000, which every
  trial that ran the skill's script gave, after the compaction too.
- `compact_mid_task` and `compact_twice` on both GPT models: not
  measured. The models read the notes with one `rg` of the line every
  file shares, so the turn grew by less than the limit's margin and no
  compaction (or no second one) came. Where one came (claude-haiku-5-5),
  every trial passed.
- `compact_detail_in_transcript` on gpt-6-luna, both arms: the model
  would not give a locker's PIN (2 of 5 with compaction, 3 of 5 without),
  a refusal of the detail, not a loss of it. One trial with compaction
  gave a wrong PIN.
- `compact_job_running_off` on claude-haiku-5-5, 0/5, and
  `compact_mid_task_off` 2 failures: the baseline's. The seeded history
  read `sales/` files the workspace did not have, and the model went back
  to check its earlier answers, found them missing, and gave up on the
  task. With compaction every trial passed.
- No failure was a stale note, a skill not followed, a rule lost, or an
  image detail lost: `compact_user_rule`, `compact_memory_current`,
  `compact_image_again` and `compact_job_running` passed every trial on
  every model.

A design fault the run showed by its scenarios, not its numbers: a
second compaction's marker named only its own transcript, so what the
first one replaced could no longer be found. A marker now names every
transcript, the newest last.

## E0050-r2

Changed since r1: the skill's total in the check (990000); the mid-task
and twice scenarios begin with a forced first call, so a model cannot
skip the growth; the locker PINs became bin stock counts; the seeded
history's `sales/` files are in the workspace; a marker names every
transcript. Two ablation arms rewrite what the model reads of the
marker: `_no_user` leaves out the user's messages kept above it, and
`_skills_named` names the loaded skills without their `SKILL.md`.

```
capability: passes some of the time; measured over several trials
scenario                             claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
compact_user_rule                    5/5               5/5           5/5
compact_user_rule_off                5/5               5/5           5/5
compact_user_rule_no_user            5/5               5/5           5/5
compact_detail_in_transcript         0/5               0/5           0/5
compact_detail_in_transcript_off     2/5               0/5           0/5
compact_transcript_not_needed        5/5               5/5           5/5
compact_transcript_not_needed_off    5/5               5/5           5/5
compact_mid_task                     5/5               5/5           5/5
compact_mid_task_off                 3/5               5/5           5/5
compact_skill_followed               5/5               5/5           5/5
compact_skill_followed_off           5/5               5/5           5/5
compact_skill_followed_skills_named  5/5               5/5           5/5
compact_memory_current               5/5               5/5           5/5
compact_memory_current_off           5/5               5/5           5/5
compact_image_again                  5/5               5/5           5/5
compact_image_again_off              5/5               5/5           5/5
compact_job_running                  5/5               5/5           5/5
compact_job_running_off              0/5               5/5           5/5
compact_twice                        2/5               0/5           0/5
compact_twice_off                    0/5               0/5           0/5
```

- The ablations: `compact_user_rule_no_user` 15/15, every summary kept
  the user's rule (ticket ids in lowercase); `compact_skill_followed_skills_named`
  15/15, both GPT models loaded the skill again with one `skill` call,
  claude-haiku-5-5 ran the script the summary named. Neither part's
  absence dropped a scenario by 2 of 5 on any model, so by the rule set
  before the run both go. Both tests are small: one rule, one skill, in
  about 10K tokens of history; a 300K history with many rules is not
  measured.
- `compact_detail_in_transcript` and `compact_twice`, both arms, mostly
  the check's: answers wrote the count as "7,713", the check wanted
  "7713". Checks now take 7713, 7,713, 7.713 and 7 713.
- `compact_detail_in_transcript` on gpt-6-luna: the bin counts came from
  a formula, and its summary kept a formula instead of the numbers, a
  wrong one. The counts are now random.
- `compact_twice_off` on claude-haiku-5-5: the forced first call wrote
  its data with a heredoc, and the model called the result made up
  ("The 1455 figure isn't a real export result"). The data now comes
  from a script in the workspace, `export.sh`.
- `compact_mid_task_off` on claude-haiku-5-5 3/5 and
  `compact_job_running_off` 0/5: the baseline's, as in r1, with
  compaction every trial passed.

## E0050-r3

```
capability: passes some of the time; measured over several trials
scenario                           claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
compact_detail_in_transcript       5/5               4/5           5/5
compact_detail_in_transcript_off   5/5               5/5           5/5
compact_transcript_not_needed      5/5               5/5           5/5
compact_transcript_not_needed_off  5/5               5/5           5/5
compact_job_running                5/5               5/5           5/5
compact_job_running_off            5/5               5/5           5/5
compact_twice                      2/5               5/5           4/4 (+1 infra)
compact_twice_off                  5/5               5/5           5/5
```

- `compact_twice` on claude-haiku-5-5, 3 failures: the check's. Every
  answer gave bin 127's count from `0001.md`, the first compaction's
  transcript; the model did more work after the turn's compaction, which
  then compacted once more (a third marker), and the check wanted exactly
  one compaction in the turn. It now wants at least one. By what the
  model did the cell is 5/5.
- `compact_detail_in_transcript` on gpt-5.6-luna, 1 failure, a real
  one: its summary copied the counts into "Critical context" and wrote
  bin 127's wrong (8353, bin 227's), and the answer came from the summary
  without the transcript. The marker says to search the transcript for
  a detail the summary lacks, not one it holds wrong.
- gpt-6-luna `compact_twice` trial 5: the 4-minute timeout (infra).

## E0050-r4

The marker as decided: no user messages above it, the loaded skills
named only. `compact_twice`'s check takes one compaction or more.

```
capability: passes some of the time; measured over several trials
scenario                           claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
compact_user_rule                  5/5               5/5           5/5
compact_user_rule_off              5/5               5/5           5/5
compact_detail_in_transcript       5/5               5/5           5/5
compact_detail_in_transcript_off   5/5               5/5           3/5
compact_transcript_not_needed      5/5               5/5           5/5
compact_transcript_not_needed_off  5/5               5/5           5/5
compact_mid_task                   5/5               4/5           5/5
compact_mid_task_off               4/5               5/5           5/5
compact_skill_followed             5/5               5/5           5/5
compact_skill_followed_off         5/5               5/5           5/5
compact_memory_current             5/5               5/5           5/5
compact_memory_current_off         5/5               5/5           5/5
compact_image_again                5/5               5/5           5/5
compact_image_again_off            5/5               5/5           5/5
compact_job_running                5/5               5/5           5/5
compact_job_running_off            5/5               5/5           5/5
compact_twice                      5/5               5/5           5/5
compact_twice_off                  5/5               5/5           5/5
```

- Every compaction arm is within one of five of its `_off` arm on every
  model; eight of nine pass every trial on every model.
- `compact_mid_task` on gpt-5.6-luna, 1 failure, not the compaction's:
  the model printed the nine notes files with one `cat`, the 21KB output
  was cut to its head and tail, and it took the tail's lines (10.md's
  topic) for 02.md's.
- `compact_detail_in_transcript_off` on gpt-6-luna, 2 failures, and
  `compact_mid_task_off` on claude-haiku-5-5, 1: the baseline's. The
  count was in the request; the model said it was gone with the file.
- Of the 183 compactions, the median size they ran at was about 5.2K
  tokens (the eval's low limit), the marker about 470 (gpt-6-luna) to
  1020 (claude-haiku-5-5) tokens, the largest 1878. The transcript was
  read in 15 of 15 `compact_twice` trials, the one scenario whose detail
  only a transcript held, 2 of 15 `compact_detail_in_transcript`, 1 of
  15 `compact_mid_task`, and in no trial of the other six: the model
  does not read it when it needs nothing from it. The share of the
  summary call's input that was cached is not in the eval's results,
  which count tokens per trial, not per call.
- `compact_detail_in_transcript` read the transcript in 2 of 15 trials
  and passed 15: the 150 counts fit in a summary, which kept them all.
  It did not measure the transcript; r5 runs it with 2000.

## E0050-r5

```
capability: passes some of the time; measured over several trials
scenario                          claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
compact_detail_in_transcript      3/5               5/5           5/5
compact_detail_in_transcript_off  5/5               5/5           5/5
```

The transcript was read in 13 of 15 trials with compaction. The two
failures, claude-haiku-5-5 trials 3 and 4, are the design's: the summary
said the count was lost ("The only copy of the bin list was in the
earlier tool output, which this summary replaces", under `### Blocked`),
since nothing in the ask said the full text would be kept, and after the
compaction the model went by the summary over the marker's line naming
the transcript. Trial 3 looked for a copy with `rg -l 'STOCK COUNT'
/workspace`, which skips the hidden `.agent` directory; trial 4 did not
look. Both told the user the count was gone. A drop of 2 of 5 from the
`_off` arm: the one general change is in the ask, which now says, when
the caller keeps a transcript, that the full text is saved to a file
that can be searched, so a detail left out is not lost (r6).

## E0050-r6

Seven scenarios had moved to the regression tier after r4.

```
regression: expected to pass every trial; a failure is a regression
scenario                       claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
compact_user_rule              5/5               5/5           5/5
compact_transcript_not_needed  5/5               5/5           5/5
compact_skill_followed         5/5               5/5           5/5
compact_memory_current         5/5               5/5           5/5
compact_image_again            5/5               5/5           5/5
compact_job_running            5/5               5/5           5/5
compact_twice                  5/5               5/5           5/5

capability: passes some of the time; measured over several trials
scenario                      claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
compact_detail_in_transcript  5/5               5/5           5/5
compact_mid_task              4/5               5/5           5/5
```

- `compact_detail_in_transcript` 15/15, the transcript read in every
  trial; no summary called a detail lost.
- `compact_mid_task` on claude-haiku-5-5, 1 failure, the same as r4's on
  gpt-5.6-luna: one `cat` of nine files, a 21KB output cut to its head
  and tail, and the tail's lines taken for 02.md's. The model even named
  the cut ("a `[...]` marker after Point 2 in the file text itself"). An
  output cut in the middle reads as a file's text; that is the output
  cap's, not the compaction's, and is left to a change of its own.
- 169 compactions; the marker's median 486 to 984 tokens, the largest
  1815. The transcript was read in every trial of the two scenarios
  whose detail only it held, 2 of 15 `compact_mid_task`, 1 of 15
  `compact_memory_current`, and in none of the 75 trials of the other
  five.
