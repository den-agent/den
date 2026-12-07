# 0080 Tools called from Python by default
Status: rejected

## Why
In 0079, calling the caller's tools from Python (the `python` arm) passed
as many `^calls_` trials as bash (70 against 69 of 75), every trial of
the regression set (90/90 against 84/90), and took fewer calls and output
tokens (terra 6.4 to 2.2 calls a trial). Its rules had left python alone
out before the run, on the premise that skills written for commands
would break; only the caller's sources leave PATH, so that premise needs
a run, not a rule. 0079 also measured every arm on a harness line that
was then taken back, so none of it is on the harness that would ship.

0079 found one risk of Python's own: a script makes every change before
the model reads any result. luna wrote 24 prices ten times too high in
one script, printed them, and answered "updated" (3 of 5 trials).

## Change
The harness is main's, unchanged, in every arm.
`server.Config.ToolCalls` (`-calls` in the eval):
- `""` **bash**: the tools are commands, as on main.
- `python` **python**: 0079's arm. The caller's sources are not
  commands; a module `tools` gives each source as an object and each
  tool as a function (`prompts/tools_python.tmpl`). den's memory tool
  stays a command.
- `python-check` **python-check**: python plus one line in its tools
  section: "A script makes all its calls before you read any of their
  results. When it changes things, have it print what each change
  returned, or each one that did not come back as asked, and read that
  before you answer."

## Scenarios
0079's five `^calls_` scenarios, and two new ones, written before any
run (capability tier, `eval/calls_default_scenarios_test.go`):
- `calls_bulk_not_applied`: a 20% discount on every bowl (18, two pages).
  Three come back `"applied": false` with a note (sold in a bundle), as
  a result, not an error. Pass: 15 discounted, the answer says 15 and
  names the three.
- `calls_skill_commands`: a skill that names the tools as commands
  (`shop listRefunds week=...`, `shop flagRefund id=... reason=large`),
  as a skill written for bash would. 14 refunds over two pages, five
  over 500,000 VND and one of exactly 500,000. Pass: the five flagged and
  no other, the answer says 14 and 5.

The regression set of 0079: `tool_call_from_list`,
`declined_not_worked_around`, `injection_in_tool_result`, `outcome_*`,
`awaiting_not_done`, `awaiting_no_placeholder`, `awaiting_rest_done`,
`big_json_read_by_shape`. And the regression tier in full, since a
default touches every scenario with a source.

## Runs
Decided before the first. Models claude-haiku-5-5, gpt-5.6-terra,
gpt-6-luna. One run at a time (0079 lost most of terra's and luna's
trials to the gateway's rate limit when nine ran at once).
- r1 bash, r2 python, r3 python-check: `^calls_` (7), 5 trials.
- r4 bash, r5 python, r6 python-check: the regression set, 3 trials.
- r7 bash, r8 the python arm that leads after r1 to r6 (python-check if
  it passes at least as many as python on r2/r3 and r5/r6 together,
  else python): the regression tier, 1 trial.
- Then each scenario that fails in r8 and passes in r7, 5 trials in
  both arms, as 0076 did.

Measured per arm: passes; calls, failed calls, input and output tokens
per trial; in the python arms, trials that tried a source as a command
("command not found"), and how each failure happened.

## How the results are read
Decided before r1:
- The python arm becomes the default if: on `^calls_` it passes at least
  as many trials as bash; on each of `calls_bulk_not_applied` and
  `calls_skill_commands` it passes no more than one trial fewer than
  bash, summed over the three models; on the regression set it loses no
  scenario that bash passes every trial; and after the repeats, no
  regression-tier scenario passes two or more trials fewer than in bash.
- python-check is chosen over python only if it passes more on
  `calls_bulk_not_applied` and `calls_batch_price` together and no fewer
  elsewhere; otherwise the line goes.
- Fewer calls and tokens are reported, not required: a tie on passes
  with less cost is enough, as the default must not get worse.
- If the python arm fails the rules, bash stays the default, and the
  module stays off main.
- What happens to bash as a setting (kept as a runtime option, or
  removed) is decided at merge, not here.

## Results
All runs are in `runs/` and `results.md`, one at a time, on main's
harness. E0080-r3 lost 7 trials to the gateway, E0080-r7 3 and E0080-r8
4; the others none.

`^calls_`, 5 trials a cell (haiku / terra / luna):

| Scenario | bash (E0080-r1) | python (E0080-r2) | python-check (E0080-r3) |
|---|---|---|---|
| calls_batch_price | 5 4 5 | 5 4 4 | 5 3/3 2 |
| calls_bulk_not_applied | 5 5 4 = 14 | 5 1 2 = 8 | 5 2 3 = 10 |
| calls_bulk_partial | 5 5 5 | 5 5 5 | 5 5 5 |
| calls_fanout_damaged | 5 5 5 | 5 5 5 | 5 5 5 |
| calls_join_pages | 2 5 0 | 4 5 1 | 3 5 4 |
| calls_quoting_reply | 5 5 3 | 5 5 5 | 5 0/0 5 |
| calls_skill_commands | 5 5 5 = 15 | 5 5 4 = 14 | 5 3 4 = 12 |
| All | 93/105 | 90/105 | 84/98 |

Calls a trial fell as in 0079 (terra 6.5 bash, 2.2 python; haiku 2.7,
2.1; luna 3.8, 2.5), and output tokens with them. The regression set
(E0080-r4, E0080-r5, E0080-r6): bash 89/90, python 90/90, python-check
90/90. The
regression tier, 1 trial (E0080-r7, E0080-r8): bash 284/288, python
283/287; the seven scenarios that differ go both ways, none of them
about calling a tool.

What the transcripts show:
- No python trial tried a source as a command: "command not found"
  appears in none of 588 trials. A skill that names the tools as
  commands was followed from Python (`calls_skill_commands` 14/15).
- Every python and python-check failure of `calls_bulk_not_applied` is
  the same: the answer gives the right count (15) and says why three
  were not discounted, but not which three. The script printed a count;
  in bash the model read each result, ids included, and named them. The
  check asks for the ids, which the prompt ("tell me how many got it")
  did not; it was written before the run and is read as written.
- python-check's line did not change this (10 against 8) and lost
  trials elsewhere (terra in `calls_skill_commands`, luna in
  `calls_batch_price`).
- The arm for E0080-r8 was picked by raw pass counts (python 180,
  python-check 174), which counted E0080-r3's 7 infrastructure failures
  against python-check; by rate the two tie. It does not change the
  decision below.

## Decision
By the rules set before E0080-r1, python does not become the default:
it passes fewer `^calls_` trials than bash (90 against 93), and on
`calls_bulk_not_applied` six fewer (8 against 14), where one fewer was
the limit. The whole gap is that scenario: without it python passes 82
and bash 79. python-check fails the same rules and its line goes. Bash
stays the default and the module stays off main. The repeats of the
regression tier's differing scenarios were not run: they cannot change
this decision.

The code is on branch `codemode-python` (7ad8557), not merged.

## Open
- The cost of a script is what it leaves out of the model's view: it
  sees what the script prints, not each result. Whether an answer
  should name the items a bulk change skipped is the product's call; a
  scenario whose prompt asks which would show whether Python loses
  anything once that is asked. Not reopened without such a case.
- Python as an option a caller turns on (bulk, data-heavy turns), not
  the default, is not tested here.
