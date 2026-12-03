# 0044 A write the output limit cut keeps its whole lines: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0044-r1 | 2026-12-03 | Before, through Bedrock with tool input streamed as it comes | 398e762 | claude-haiku-5-5 (Bedrock `global.anthropic.claude-haiku-5-5`); 20 trials | `long_write_split` | 12/20 |
| E0044-r2 | 2026-12-03 | After: a cut write keeps its whole lines in `<path>.part`, and a cut that kept something is progress | the same, plus the change | the same | the same | 16/20 |

Transcripts: `eval/out/E0044-r1/` and `r2/` on the machine that ran them.
Both ran through a local gateway that turns OpenAI chat completions
into Bedrock's ConverseStream, with fine-grained tool streaming on, so
a cut call reaches the loop with the input the model wrote (a write cut
by a 1,200-token limit carried 2.6 KB of its content).

```
            pass   output tokens   input tokens   calls
            /20    per trial       per trial      per trial
E0044-r1    12     5,980           66,382         9.6
E0044-r2    16     6,631           80,991         11.0
```

Every trial after kept lines at least once. Where the kept part met the
rest, the seam was right in every trial that finished: the 16 passes are
byte for byte. None left the `.part` file and said the work was done.
Output tokens rose by a tenth instead of falling: after a keep, the
model went on with `cat >> words.txt.part` in bash, whose cut calls keep
nothing, and it looked at the part file first (`wc -l`, `tail`), two
calls more a trial.

The failures, read one by one, step by step:

```
                                          before          after
three cuts in a row, two of them in       1, 6, 12        8
  steps whose whole calls grew the file
an empty answer before the file was       8, 11, 16       none
  whole
replies cut before any text or whole      17, 20          11, 13, 18
  call (not stored), the last cuts
```

The replies not stored are new on this gateway: Bedrock streams a cut
call's input, so a reply cut with nothing in it is one whose reasoning
took the limit, the risk 0030 named. In two failures before (16, 20)
the model also ended a whole write in the middle of a line on its own,
not a cut.
