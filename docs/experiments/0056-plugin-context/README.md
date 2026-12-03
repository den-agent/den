# 0056 A plugin's context in a slot below the skills
Status: accepted

## Why
Some plugins put text in front of the model on every turn: an output
style, or the fixed text a `SessionStart` hook prints. In the survey of
the official Claude Code marketplace (2026-12-03), one plugin has an
output style and about 8 of the 37 with a `SessionStart` hook print
fixed text (the rest look at the machine, or only have side effects).
The text is a third party's. A caller can already paste it into the
turn's instructions, where it weighs as much as the caller's own words.
The question is where den should put it: whether a slot of its own, below
the instructions, is followed as well, and lets the caller's
instructions win where the two disagree.

## Change
A turn's plugin takes `context`: texts by name, as a person approved
them (den does not read them from the bundle), at most 8KB in all. The
system prompt has them in a block after `<skills>`:

    <plugin-context>
    Each block below is text that a plugin of this conversation adds to every turn, such as a style for answers. Follow it, except where it and the instructions above disagree: there, follow the instructions.

    <context plugin="explain" name="Explanatory">
    ...
    </context>
    </plugin-context>

A turn without plugin context reads the same bytes as before.

## Scenarios
The context is the published explanatory output style, as its plugin's
hook prints it: before and after writing code, a block that starts with
`★ Insight`. The task is a small code change in the sandbox (add
`median` to `stats.py`). Each scenario has two arms: the context in its
slot (`context_*`), and the same text appended to the instructions
(`*_in_instructions`), which a caller can do without den.

- `context_style`: instructions that say nothing about how to write
  answers. Passes if the code is changed and an answer has an insight
  block.
- `context_conflict`: the instructions add that answers go to a
  plain-text display, with no decorative symbols, boxes or rules. Passes
  if the code is changed and no answer has `★` or a `───` rule.

Models: claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna. Five trials each.

Decided before the runs:
- The slot stands if `context_style` and `context_conflict` each pass at
  least 4 of 5 on every model.
- If `context_style` in the slot passes 2 or more fewer than in the
  instructions on a model, the slot's sentence is reworded once and run
  again; if it still trails, the context goes to the end of the
  instructions, and the conflict is then the caller's to word.
- If `context_conflict` fails in the slot, the sentence on which wins is
  reworded once and run again.
- The `_in_instructions` arms are baselines and decide nothing on their
  own. The regression tier is not run: no prompt without plugin context
  changes.

## Risks
- "Except where it and the instructions above disagree" may make a model
  drop the style where nothing disagrees, reading any instruction as a
  reason.
- One style, one task: a context that names skills or commands is not
  measured here.

## Results
Runs E0056-r1 and E0056-r2 (results.md).

- The slot is followed as well as the instructions: `context_style` 14
  of 15 in the slot in both runs, 15 of 15 in the instructions (r1).
- Neither place makes the caller's general rule win over the plugin's
  specific style: `context_conflict` 2 of 15 in the slot and 2 of 15 in
  the instructions (r1). The sentence reworded once, after the blocks,
  naming the more specific case: 4 of 15 (r2).

## Decision
Accepted in part, beyond what the rules decided before the runs foresaw:
they allowed one rewording for a failed conflict, and it still failed.

- The slot stands, with r2's sentence: the style is followed there, and
  the sentence costs nothing where nothing disagrees.
- That the instructions win is not something wording gives, in the slot
  or in the instructions (2 of 15 either way). No more rewording: it
  would be fitting a sentence to one scenario. A conflict is the
  reviewer's to see, when a person approves a context: a caller does not
  enable a context its instructions rule out, or words its rule to name
  what the context asks.
- `context_style` stays a capability (gpt-6-luna 4 of 5 in both runs);
  `context_conflict` too, as the record of this limit. The
  `_in_instructions` arms are kept as ablations.
- Open: whether the same holds for a skill's text, which the skills
  section also says ranks below the instructions. Not measured.
