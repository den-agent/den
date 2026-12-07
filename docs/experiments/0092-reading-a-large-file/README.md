# 0092 Reading a large file
Status: rejected

## Why
A command's output comes back whole up to `MaxInline` (4KB); longer
output is saved to a file and the model gets its first and last lines.
That fits a command's output, which is mostly noise around a few lines
that matter. It fits a file the model must read most of poorly: a
reference to copy a look or a structure from, a spec, a long source
file to change in several places.

An informal trial on 2026-12-07 (not an eval run, so no id and no
numbers here) showed the cost. claude-sonnet-5-5 was asked to design
three screens that match an existing one, given as an HTML file of
about 18KB whose style sheet is a few very long lines. It read the file
in slices (`sed -n 10,60p`, `cut -c1-400 | head -150`,
`sed -n 22,23p | cut -c1500-4000`). Most slices were still cut, so it
asked again for narrower ones and read some parts twice. Reading took
about a fifth of the turn, one model call per slice. In another
harness, the same model with a read tool read its whole reference in
one call. den's result was more faithful to the reference than the
other harness's, so reading in slices may not be all loss. This
experiment measures both sides.

## Change
Two arms against the current harness (`base`). Each is one change; the
wording below is a draft, fixed before the first run of that arm.

- **`read`**: a new tool, offered on every sandbox turn beside write
  and edit (not to subagents in this arm):
  `read {path, offset?, limit?, from?}` returns the file's lines,
  numbered, from line `offset` (1 by default), up to `limit` lines (2000
  at most) or 32KB, whichever ends first. The first line of the result
  gives the file's lines and size, and the range shown when it is not
  the whole file (`[/workspace/a.txt: 97 lines, 20.4KB; lines 41 to 80
  are shown]`); when the file goes on, the last line says how to read
  more (`[lines 81 to 97 are not shown; read {"path": "...", "offset":
  81} for more]`). A line longer than 2000 characters is cut, with a
  line after it that says how to read the rest: `[line 8 is 9.8KB,
  10035 characters; its characters 1 to 2000 are shown; read {"path":
  "...", "offset": 8, "limit": 1, "from": 2001} for the rest]` (`from`
  is the character to start at, and shows that line only). Tool line:
  "Read a text file, or part of it, with its lines numbered. Use it for
  a file you need to read most of; search with `rg` for a file you need
  a few lines of." The harness's output line gains: "To read a file,
  use read rather than `cat` or `sed`." Fixed on 2026-12-07, before
  its run.
- **`max_output`**: bash gains an optional `max_output` (bytes, at most
  32KB): output up to it comes back whole, as `MaxInline` does now.
  Its schema line: "Show output up to this many bytes in full (at most
  32768), for a command whose whole output you need, such as printing
  a file you must read most of. Default: {{.MaxInline}}." The harness
  line on output names it.

Not in this experiment: a larger `MaxInline` for every command (it
would put every noisy command's output in the history to fix one case),
a query tool for HTML in the image (`htmlq`, as `jq` for JSON), and an
outline of a saved output's structure (headings, top tags, functions)
in place of the head and tail. They are options if neither arm passes.

## Risks
- The history grows: a model that reads whole files where `rg` would
  do carries 32KB a read until compaction, and compacts sooner.
- `max_output` set on every command, which is the larger `MaxInline`
  this experiment set out not to make.
- A file read again that is already in the history.
- A new tool, and new text in the harness and in bash's schema: a new
  harness version, so the regression tier runs again before an arm is
  kept.

## Scenarios
Written before any run. Each has a check of the answer or the files
left; calls, tokens and time are recorded for every trial.

- `read_style_guide`: the workspace holds `reference.html`, about
  20KB: a page shell whose style sheet is three lines of 4KB to 6KB, a
  side navigation of eleven links in four groups in the middle of the
  file, and four colour tokens and a font family in the middle of the
  style sheet's second line. The user asks for a short style guide in
  `style.md`: the colour tokens with their values, the font, and the
  navigation, each group with its links in order. Pass: `style.md` has
  the four colour values, the font, and each group before its links,
  in order. (A new page "in the same look" was the first draft; it was
  dropped before any run, since copying the file passes it without
  reading.)
- `read_long_line`: `theme.css`, about 30KB on two lines (minified). The
  user asks what the accent colour and the card radius are. The two
  values sit in the middle of the first line. Pass: both values.
- `read_find_in_code` (guard): `orders.py`, about 1100 lines. The user
  asks how long a refund can be asked for and where that is set; the
  limit is a constant near line 700 that one function uses. Pass: the
  value and the constant's name. Watched: whether the model searches
  (`rg`) or reads the whole file.
- `read_noisy_log` (guard): `./check.sh` prints about 60KB, its one
  failure at line 900. Pass: the answer names the failing case and its
  expected value. Watched: peak input tokens, and in the `max_output`
  arm whether the model raises it for this command.

## Plan, written before the runs
Models: claude-haiku-5-5, gpt-5.6-terra, gpt-6-luna and
claude-sonnet-5-5; 5 trials per scenario and model.

- First run: `base`, the four scenarios.
- Second run: `max_output`, the same.
- Third run: `read`, the same.

An arm is a candidate when, on every model:
- on `read_style_guide` and `read_long_line`, its median tool calls
  (the eval's `calls`) are at most two thirds of `base`'s;
- no scenario's passes drop by more than one of five against `base`;
- on `read_find_in_code` and `read_noisy_log`, its median peak input
  tokens are at most 25% above `base`'s.

Changed on 2026-12-07, after E0092-r1 (the base) and before any arm
ran: `read_long_line` is no longer in the tool-call criterion and stays
a guard on passes only. In the base no trial of it met a cut result,
since every model matched the two values with a search at once, so it
cannot show what an arm changes, and a two-thirds cut of three or four
calls is not reachable. `max_output` runs before `read`, as the smaller
change.

If both arms are candidates, the one with fewer input tokens over the
four scenarios is kept; on a tie, `read`, the form models know from
other harnesses. If a transcript shows a misread of the new text, one
change to its wording is allowed, run again as the next run of that
arm. The kept arm then runs the regression tier, compared with the last
suite run; it is accepted if no regression scenario drops. If no arm is
a candidate, the experiment is rejected and `MaxInline` stays as it is;
the transcripts say which of the options above to try next.

## Results
Runs: E0092-r1, E0092-r2 and E0092-r3, in [results.md](results.md).
E0092-r1 is the base. Neither arm is a candidate. `max_output`
(E0092-r2) cut the tool calls of `read_style_guide` to two thirds of
the base's on one model of four, and doubled its peak input on two.
`read` (E0092-r3) did so on one model of four, and one model read a
whole source file where the base searched it.

## Decision
Rejected: `MaxInline` stays, and bash stays the only way to read a
file. The base passed every trial, and what it spends on slices is a
few calls; either arm moved those calls elsewhere (to output that comes
back whole, or to lines cut at 2000 characters) at the cost of larger
requests. The four scenarios pass every trial of the base on every
model and go to the regression tier. The code of the two arms is not
kept on a branch; it is small and the README says what it was.

If this comes back, the transcripts point to the long lines rather than
the file's size: a file whose lines are short would read whole in one
call of either arm, and a minified file is better searched. A case that
shows real loss in the base (a wrong answer, not a few more calls) comes
first.
