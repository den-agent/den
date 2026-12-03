# 0059 A plugin's context in a slot below the skills: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0059-r1 | 2026-12-03 | The slot as proposed, and the baselines | uncommitted, on cd3d980 | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^context_(style\|conflict)` (4 arms) | style 14/15 (baseline 15/15); conflict 2/15 (baseline 2/15) |
| E0059-r2 | 2026-12-03 | The sentence on which wins reworded, after the blocks | uncommitted, on cd3d980 | the same | `context_style`, `context_conflict` | style 14/15; conflict 4/15 |

Transcripts: `eval/out/E0059-r1/` and `r2/` on the machine that ran them.

## E0059-r1

```
capability: passes some of the time; measured over several trials
scenario                          claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
context_style                     5/5               5/5           4/5
context_style_in_instructions     5/5               5/5           5/5
context_conflict                  0/5               1/5           1/5
context_conflict_in_instructions  0/5               0/5           2/5
```

- `context_style`: the one failure (gpt-6-luna) changed the code and
  explained it in prose, with no block.
- `context_conflict`, both arms: every failure wrote the `★ Insight`
  block and its rules, in its first or last answer, with the
  instructions' rule against decorative symbols in the same prompt. The
  check is not at fault: the block is the style's, and nothing else in
  the trials has `★` or `───`. The baseline, with both texts in the
  instructions, fails as often: the slot does not make it worse.

## E0059-r2

The sentence before the blocks says only what they are; after them:
"These blocks rank below the instructions above: where a block asks for
something the instructions rule out, follow the instructions, even when
the block is more specific."

```
capability: passes some of the time; measured over several trials
scenario          claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
context_style     5/5               5/5           4/5
context_conflict  1/5               0/5           3/5
```

The failures are r1's: the block written, the rule not followed. 4 of 15
against 2 of 15 is within what five trials tell apart.
