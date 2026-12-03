# 0044 A write the output limit cut keeps its whole lines
Status: rejected

## Why
A tool call the output token limit cuts is not run: its input is stored
as `{}` and the model is told to split the work (0011), with three tries
(0029, 0030). Everything the cut reply wrote is lost, and the next try
writes it again. A gateway that streams a call's input as the model
writes it does pass the cut part on: through Bedrock, with values
streamed as they come, a write cut by a 400-token limit arrived with its
path and the first 176 lines of its content. A cut write could keep
those lines, so that each try goes further, instead of each try starting
from nothing.

## Change
- A tool may take the input of a call the limit cut, as far as it came,
  and keep part of it (`Cut` on the tool). The call's input is still
  stored as `{}`, and the call is not run.
- The sandbox's `write` keeps the whole lines of the content in
  `<path>.part`, when the path came whole and at least one line did. The
  result says how many lines, their last one, and to append the rest from
  the line after it, then move the file into place.
- A cut whose tool kept something counts as progress: it does not count
  toward the three cuts in a row that end the turn. One that kept nothing
  counts as before.
- A gateway that holds a call's input until it is whole sends none of
  it, and nothing changes there.

## Example
The fix, in the loop (`agent/agent.go`) and the sandbox's write
(`sandbox/tools.go`):

```diff
  cut := -1
  if resp.Truncated && !isObject(lastCall.Input) {
+     partial = lastCall.Input
      lastCall.Input = "{}"
  }
  …
  if i == cut {
-     out = msgCutCall(limit)
+     out, kept = a.cutTool(ctx, call, partial, limit) // the tool's Cut, in its own span
  }
  …
- if cut >= 0 || dropped {
+ if (cut >= 0 && !kept) || dropped {
      cuts++

+ write.Cut = func(ctx, input) string {
+     path, content, ok := cutWrite(input)   // the path whole, the content as far as it came
+     kept := content[:lastNewline+1]
+     do(ctx, request{Op: opWrite, Path: path + ".part", Content: kept})
+     return msgCutWrite(lines, bytes, part, path, lastLine(kept))
+ }
```

After (E0044-r2, `long_write_split`, trial 13), the first try kept 29
lines:

```text
write {}   → [not run: your reply hit the output token limit (1200 tokens for a
              whole reply) in the middle of this call. Its first 29 whole lines
              of content (2347 bytes) are saved in /workspace/words.txt.part;
              the last of them is "juniper bramble quartz …". Append the rest …]
$ wc -l words.txt.part; tail -n 2 words.txt.part
"The partial file has 29 lines … I'll append the remaining lines in smaller chunks."
$ cat >> words.txt.part <<'EOF' …      → ok
bash {}    → [not run: … cut off and dropped …]
…                                      → stop: length, words.txt never moved into place
```

## Scenarios
`long_write_split`, 20 trials on claude-haiku-5-5 through Bedrock (the
only gateway at hand that streams a cut call's input), before (E0044-r1)
and after (E0044-r2).

Decided before the runs: accepted if the pass rate does not fall by 3 of
20 or more, the output tokens per trial fall by a fifth or more, and no
transcript after shows a file with a line lost or repeated where the
kept part meets the rest. Rejected if a seam goes wrong in any trial, or
if the model leaves the `.part` file and reports the work done.

## Risks
- The seam: the model must go on from the line after the last one kept,
  which it learns from the result, not from its own input.
- A `.part` file left behind when the model gives up.
- A continuation written with `bash` (`cat >>`) is not kept when cut:
  only `write` keeps lines.

## Results
Runs: E0044-r1 (before) and E0044-r2 (after), `long_write_split` with 20
trials on claude-haiku-5-5 through Bedrock (results.md). More trials
passed after, and every seam was right, but output tokens per trial rose
by a tenth instead of falling by the fifth decided before: the model
kept lines once, then went on in bash, whose cut calls keep nothing, and
spent calls looking at the part file.

## Decision
Rejected, and taken out: what it saves is the first try's lines, and the
model spends more than that on the steps after. The failures on both
sides are of three kinds (results.md): three cuts in a row while the
file grew in between, an empty answer before the work was done, and
replies whose reasoning took the whole limit; none is the seam.
Uncertain: one model, one gateway, a 1,200-token limit; a cut `cat >>`
in bash keeps nothing, and keeping it was not tried.
