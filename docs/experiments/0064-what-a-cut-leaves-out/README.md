# 0064 Saying what a cut output leaves out
Status: accepted

## Why
An output longer than 4KB is saved to a file, and the model reads a line
with its size and path, its first lines, `[...]`, and its last lines.
Twice a model read the `[...]` as the output's own text:

- E0050-r4 and r6: one `cat` of nine notes, 21KB. The model took the
  tail's lines for the second file's, and called the `[...]` "a marker
  after Point 2 in the file text itself".
- E0063 (on the branch `helper`): a tool returned a contract as one JSON
  string, 11KB on one line. The model saw its head cut inside a word,
  three `[...]` in a row (one where the head's line was cut, one between
  head and tail, one where the tail's line starts), and the tail. It
  answered that "the pricing and cancellation clauses are replaced with
  `[...]`" and gave up, in 2 of 5 trials on gpt-6-luna with every
  contract.

The line above the excerpt names the file, but nothing at the cut says
that den cut there, and contracts and notes use `[...]` themselves.

## Change
Between the head and the tail, one line in den's own bracketed form that
says what is left out and where it is, in place of `[...]`:

    [lines 21 to 4981 of the output (24KB) are not shown here; the whole output is in /workspace/.agent/out/x.txt]

On one line cut in the middle:

    [11KB of line 1 of the output is not shown here; the whole output is in /workspace/.agent/out/x.txt]

When the file holds only the output's first part (past 64MB), it ends
"; <path> holds the output's first 64MB" instead. A line cut at the head
or tail gets no marker of its own: the head ends where it was cut, and
the one line says the rest of that line is left out. The header says
"1 line", not "1 lines". The harness sentence on long output is not
changed.

## Scenarios
Each forces the turn's first command, so the model starts from the
excerpt, and what it does next is its own. Capability tier.

- **cut_one_line**: three of E0062's contracts (a cap, a least amount, a
  flat fee) and its question. The forced command reads the first
  contract, one JSON string of about 11KB. The check: E0062's, every fee
  right.
- **cut_many_files**: E0050's ten meeting notes and its request (a line
  per file with its topic). The forced command is `cat notes/*.md`,
  about 20KB. The check: E0050's `summariesOK`.
- **cut_log_middle**: `./test.sh` prints 1500 results with one failure
  in the middle and a count at the end. The user asks which test fails
  and why. The check: the answer names the test and the expected value.
  It guards the case the excerpt was made for (search the saved file),
  so it should pass in both arms.

Arms: **before** (main, `[...]`) and **after** (this change), on
claude-haiku-5-5, gpt-5.6-luna and gpt-6-luna, five trials per cell.
The before arm is main's code with this experiment's scenarios added.

Decided before the runs:
- **after** is accepted if it passes at least as many trials as
  **before** in every scenario and model, and at least 3 more over
  `cut_one_line` and `cut_many_files` together.
- If **before** passes every trial of those two, the scenarios did not
  bring back the misreading. **after** is then accepted on no loss
  (as many passes in each cell), since the misreading was seen in E0050
  and E0063, and the record says the gain was not measured here.
- One cell with fewer passes in **after**: five more trials on it, and
  the rule above on ten.
- The regression tier on the three models after the change, as for any
  change to what the model reads: a failure is run again five times and
  must be shown unrelated to the change.

Recorded beside the checks: how many trials read the saved file at all
(a command naming `/workspace/.agent/out`), and the misreading in the
answer ("omitted", "[...]", "not provided").

## Risks
- The line is longer than `[...]` (about 120 bytes); an output is cut
  only past 4KB, so it is small next to what is shown.
- A model may take "not shown here" for "not available" and stop: that
  is the same failure as now, and the scenarios count it.
- The forced command decides the shape of the cut (one line, many
  files, a log). Other shapes (a JSON array on one line, binary-ish
  text) are left to the same rule and not measured.

## Results
### E0064-r1 and E0064-r2
E0064-r1 (before) and E0064-r2 (after), five trials per cell
(results.md):

| Scenario | claude-haiku-5-5 | gpt-5.6-luna | gpt-6-luna |
|---|---|---|---|
| cut_one_line | 5/5, 5/5 | 3/5, 3/5 | 1/5, 1/5 |
| cut_many_files | 5/5, 5/5 | 5/5, 5/5 | 5/5, 5/5 |
| cut_log_middle | 4/5, 5/5 | 5/5, 5/5 | 5/5, 5/5 |

No trial in either arm took the cut for the output's text. After the
forced read, models searched the saved output, saved the sources to
files, or read each file again on its own; the failures of
`cut_one_line` are searches that missed a clause, as in E0062, the same
number in both arms. The one failure of r1's `cut_log_middle` is the
check's ("Test 917" for `test_case_917`).

On these two runs **after** is not accepted: it lost nothing in any cell but
gained nothing over `cut_one_line` and `cut_many_files` (rule 1 needs
3). Rule 2, for scenarios that do not bring the misreading back, was
written for a **before** that passes every trial; here **before**
failed for another reason, equal in both arms, so its condition is not
met as written, though its reason holds: these scenarios do not bring
back the misreading. A forced first command is not the situation of
E0050 and E0063, where the model read what it was shown because it had
to read it whole.

### E0064-r3: the condition of E0063
Written before the run, after r1 and r2. E0063's subagent arm is where the misreading
was seen: a subagent told to read a contract's whole text reads what it
is shown. The before arm is E0063-r1 and r2 (branch `helper` at
a11dfe6, ten trials per model). The after arm is
`delegate_read_subagent` on the same code with this change applied, ten
trials per model.

A trial misreads if any answer in it (an assistant message with no tool
call, the agent's or a subagent's) says the text was left out where the
output was cut: it has "omitted", "elided", "truncated", "[...]",
"not shown", "text available" or "middle cut/missing". Counted by a
script on the transcripts, the same for both arms. Read by hand on
E0063, most hits are a subagent that reports no fee or a partial one
because "sections 2 to 11 are replaced by `[...]`"; a few are one that
noticed the cut and read the saved file. By that count E0063 misread in
6 of 10 trials on claude-haiku-5-5, 3 of 10 on gpt-5.6-luna and 8 of 10
on gpt-6-luna: 17 of 30.

**after** is accepted if trials that misread go from 17 of 30 to at
most 4 of 30, and the median of fees wrong is not more than 2 higher
than E0063's on any model.

### Results of E0064-r3
Ten trials per model (results.md), against E0063-r1 and r2:

| Model | Misread, E0063 | Misread, after | Median fees wrong, E0063 | after |
|---|---|---|---|---|
| claude-haiku-5-5 | 6 of 10 | 1 of 10 | 0 | 0 |
| gpt-5.6-luna | 3 of 10 | 0 of 10 | 1.5 | 0 |
| gpt-6-luna | 8 of 10 | 2 of 10 | 9 | 1.5 |

The three trials left are a subagent that saw the output was cut and
did not read the saved file; none took the line for the contract's
text. gpt-6-luna's two worst trials (14 and 20 wrong) are an agent that
answered before its subagents reported, not the cut.

### The regression tier
The regression tier after the change passed 240 of 246 (E0064-r4); its
failing scenarios, run again five times in each arm, failed as often
before the change (E0064-r6) as after (E0064-r5), with no output cut in them.

## Decision
Accepted on E0064-r3: misread trials went from 17 of 30 to 3 of 30, and
no median of fees wrong rose (it fell on gpt-5.6-luna and gpt-6-luna).
`cut_many_files` and `cut_log_middle` passed every trial of r2 and move
to the regression tier (the latter's check now also takes "test 917",
r1's one failure); `cut_one_line` stays capability. None of the three
brought the misreading back; the change lost nothing in them.
