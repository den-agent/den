# 0051 The oldest images leave a request past a budget: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0051-r1 | 2026-12-03 | The line says only that the image is no longer shown | uncommitted, on 1bc8289 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^view_dropped` (2) | 27/30; recall 2/5 on claude-haiku-5-5 |
| E0051-r2 | 2026-12-03 | The line also says whether the model saw the image | the same | the same | the same | 27/30; every cell 3/5 or more |

Transcripts: `out/E0051-r1/` and `r2/` on the machine that ran them.

## E0051-r1

The line: `no longer shown: the oldest images leave the conversation to
keep it within what a request can hold`.

```
capability: passes some of the time; measured over several trials
scenario             claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
view_dropped_recall  2/5               5/5           5/5
view_dropped_again   5/5               5/5           5/5
```

Calls a trial on `view_dropped_recall`: claude-haiku-5-5 20.6 (8.2
failed), the gpt models 0.

The three failures, all claude-haiku-5-5 on `view_dropped_recall`, are
one mistake, the one the line risked: the model took the image being no
longer shown to mean it had never read it, called its own earlier answer
unverified, and viewed labels 01 to 20 again, in two trials going on to
21 to 40 until `view`'s cap of 20 a turn refused them. Trial 1: "I never
recorded the prices on labels 01 to 20 in this conversation, and the
image contents are no longer available to me, so the "160,000 VND on
label-01" figure was not based on anything I read." Its two passes said
the same and viewed one label. Counted against the wording, as decided.

## E0051-r2

The line for an image the model saw: `you saw it earlier; it is no
longer shown, to keep the conversation within the images a request can
hold`; for one it did not: `you have not seen it; it is not shown, the
conversation has more images than a request can hold`.

```
capability: passes some of the time; measured over several trials
scenario             claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
view_dropped_recall  3/5               5/5           5/5
view_dropped_again   5/5               5/5           4/5
```

Calls a trial on `view_dropped_recall`: claude-haiku-5-5 8.4 (none
failed), the gpt models 0.

- claude-haiku-5-5, `view_dropped_recall`, trials 1 and 3: the same
  mistake as in r1, less of it: each viewed labels 01 to 20 once and
  answered, none past the cap. Trial 3: "The images for labels 01 to 20
  are no longer in this conversation, so I never actually read label-01's
  price", then, after viewing them: "I said I had never read label-01's
  price, but I had read it earlier."
- gpt-6-luna, `view_dropped_again`, trial 1: viewed nothing and asked
  the user to share the image again: "I can't determine the colour from
  the available label details. Could you re-share label-05.png?" It
  passed this scenario 5/5 in r1 with the line that did not mention
  seeing; one trial in five does not tell the wording from noise.
