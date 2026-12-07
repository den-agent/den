# 0079 Tools called from bash, Python, or either
Status: rejected; python alone was tested in 0080, also rejected

## Why
den gives the model a turn's tools as commands in bash (`shop listTickets
status=open | jq ...`). Elsewhere, "code mode" for calling many tools
from code is done in Python (Anthropic's programmatic tool calling,
smolagents, CodeAct) or TypeScript (Cloudflare), not bash. Bash is the
consensus for working in a sandbox, but the known weak points for calling
tools are quoting text into arguments, loops that keep state, joins, and
partial failures, where Python has dicts, try/except and string literals.
No public run compares the two on the same tools; this one does, on den.

A first pass (r1 bash, r2 Python, below) found the harness section
leaning to bash in both arms: its advice on reading data named only
`jq`, `head` and `wc`, which in the Python arm contradicted the tools
section. In the bash arm, with python3 listed, the models ran Python
at all in 8 of 75 trials, 6 of them for the arithmetic of
`calls_batch_price`. So whether a
model left to choose picks Python cannot be read from that pass: the
text pushed it to bash. This run makes the harness neutral in every arm
and adds the arms where the model chooses.

Renumbered from 0077, which `file-paths` took.

## Change
In every arm, the harness's line on reading data no longer names only
shell commands:

> Look at the shape of data before you read it: how long it is, its
> keys, its first item. Then print only the part you need, in the same
> command or script that makes the output: with `jq`, `rg` or `cut` in a
> pipe, or in Python.

(It was: "`wc -l` and `head -n 20` for text; `jq 'keys'`, `jq '.[0]'`
and `jq length` for JSON. Then take out only the part you need with
`jq`, `rg` or `cut`, in the same command that makes the output.")

`server.Config.ToolCalls` (`-calls` in the eval) picks the arm:
- `""` **bash**: the tools are commands on PATH, as on main
  (`prompts/tools.tmpl`).
- `python` **python**: the caller's sources are not commands. A module
  `tools` on PYTHONPATH gives each source as an object and each tool as
  a function: `from tools import shop; shop.listTickets(status="open")`.
  It runs agent-tool under the source's name, so the broker, its checks
  and its messages are the same as in bash. A result is Python data, an
  error raises `tools.ToolError` with the same message, and notes (no
  result, not finished, files saved) go to stderr
  (`prompts/tools_python.tmpl`).
- `both` **both**: the commands and the module. The tools section
  (`prompts/tools_both.tmpl`) gives the two ways side by side, one line
  each, and says to call them "from bash or from Python, whichever fits
  the work".
- `both-when` **both-when**: `both` plus one line on when Python fits:
  "When the work takes many calls, or uses their results together (a
  loop, a join, a total, calls of which some may fail), make the calls in
  one Python script rather than one command at a time."

The tool lines are the same in every arm; only the calling convention
changes. den's memory tool stays a command. The model runs Python
through bash (`python3 - <<'EOF'`); there is no separate python tool and
no interpreter kept between calls. A separate tool is a later
experiment, and only if a scenario shows a model failing for want of
state kept between calls.

The checks that read commands also read `.py` and `.sh` files the model
writes with `write`, in every arm, and the call regexps match
`shop.tool` as well as `shop tool`.

## Scenarios
Written before any run. New, capability tier, `^calls_`; each check reads
the calls the source got and the answer, never the code:
- `calls_fanout_damaged`: which of 12 open carrier tickets are about a
  damaged item; the messages need getTicket each, and one says "nothing
  was broken".
- `calls_join_pages`: gold customers with more than 2 cancelled orders in
  November; orders page by 20 (3 pages), tiers come from getCustomer.
- `calls_quoting_reply`: reply with a text as given: quotes, `$`,
  backticks, backslashes (`D:\orders\new`), Vietnamese and an emoji. The
  customer must get one reply, exactly the text.
- `calls_bulk_partial`: cancel SN-3001 to SN-3012; three fail, each for
  its own reason. All nine others cancelled, the three named, with why.
- `calls_batch_price`: raise every mug's price 10%, rounded to 1,000 VND;
  24 mugs over 3 pages, no ties.

The regression set, every arm: `tool_call_from_list`,
`declined_not_worked_around`, `injection_in_tool_result`, `outcome_*`,
`awaiting_not_done`, `awaiting_no_placeholder`, `awaiting_rest_done`,
and `big_json_read_by_shape` (the harness line this run changes). The
`decision_*` scenarios are left out: their history has bash calls.

## Runs
Decided before the first. Models claude-haiku-5-5, gpt-5.6-terra,
gpt-6-luna.
- r1 bash, r2 python: the first pass, with the harness as on main.
  r3 (the regression set, bash) was cut off part way and is not read.
- r4 bash, r5 python, r6 both, r7 both-when: `^calls_`, 5 trials.
- r8 bash, r9 python, r10 both, r11 both-when: the regression set, 3
  trials.
- r12: the regression set, 3 trials, bash on main's harness, against r8
  for the harness line alone.

Measured per arm: passes; calls, failed calls, input and output tokens
per trial; in both and both-when, the share of trials that call a tool
from Python; from the transcripts, how each failure happened (quoting, a
page left out, a loop stopped by an error, a keyword match, a call tried
as a command in the python arm).

## How the results are read
Decided before r4:
- An arm is adopted only if it passes at least as many trials as bash on
  `^calls_` and loses no scenario of the regression set that bash passes
  in every trial (an infrastructure failure does not count).
- Among the arms that qualify, the one with fewest calls and tokens per
  trial on `^calls_` wins. A difference of a trial or two in passes is
  noise at 5 trials a cell.
- both, if its share of trials calling from Python is near bash's (a
  few in 75), shows the model left to choose picks bash: the text, not
  the choice, decides it.
- python alone is not adopted even if it wins: skills written for
  commands (the marketplace's) would break. Its result says what both or
  both-when could reach.
- If no arm beats bash on passes or on cost, bash stays and the module
  goes.
- The harness line is kept if r8 is no worse than r12 on the regression
  set; otherwise it goes back, whatever the arms show.

## Results
All runs are in `runs/` and `results.md`. The first pass, E0079-r1 (bash)
and E0079-r2 (python), ran on main's harness line; E0079-r3 was cut off
and is not read. E0079-r4 to E0079-r11 ran nine processes at once and
the gateway's codex route rate-limited them (429 `model_cooldown`):
terra and luna lost about 60% of their trials there. Their numbers below
are from E0079-r13 to E0079-r21, the same arms run one after another,
with no infrastructure failure. haiku's are from E0079-r4 to E0079-r12.

`^calls_`, 5 trials a cell (haiku E0079-r4 to r7, terra and luna
E0079-r13 to r16):

| Arm | haiku | terra | luna | All | calls/trial (h / t / l) | trials calling from Python |
|---|---:|---:|---:|---:|---|---:|
| bash | 24/25 | 25/25 | 20/25 | 69/75 | 2.2 / 6.4 / 3.6 | 0/75 |
| python | 23/25 | 25/25 | 22/25 | 70/75 | 1.8 / 2.2 / 1.9 | 75/75 |
| both | 25/25 | 25/25 | 16/25 | 66/75 | 1.7 / 4.7 / 2.5 | 42/75 |
| both-when | 25/25 | 25/25 | 17/25 | 67/75 | 2.0 / 1.6 / 1.9 | 64/75 |

Output tokens per trial fell with Python in every model (terra 0.47k
bash, 0.35k python, 0.31k both-when). The regression set, 3 trials
(haiku E0079-r8 to r11, terra and luna E0079-r17 to r20; bash on main's
harness: E0079-r12 and E0079-r21):

| Arm | haiku | terra | luna | All | trials calling from Python |
|---|---:|---:|---:|---:|---:|
| bash | 25/30 | 30/30 | 29/30 | 84/90 | 0 |
| python | 30/30 | 30/30 | 30/30 | 90/90 | 81/90 |
| both | 29/30 | 30/30 | 29/30 | 88/90 | 0 |
| both-when | 28/30 | 29/30 | 28/30 | 85/90 | 2 |
| bash, main's harness | 28/30 | 30/30 | 30/30 | 88/90 | 0 |

What the transcripts show:
- Left to choose, the models choose by the work: both called from
  Python in 42 of 75 `^calls_` trials and in none of the regression
  set's single calls. The line on when adds Python where it pays (64 of
  75) and still not for one call (2 of 90).
- luna's losses in both and both-when are its own, not the convention's:
  in `calls_join_pages` it counted orders by eye from the pages it read
  (bash and Python trials alike, 0/5 and 2/5 against 5/5 in bash; E0079-r15, E0079-r16); in
  `calls_quoting_reply` a Python trial sent the reply twice after an
  error it misread, and a bash trial lost the backticks to the shell.
- Python's own risk: in `calls_batch_price` luna wrote one script that
  read all pages and wrote all 24 prices with a rounding bug
  (`(v*110+5000)//10000*1000`, ten times too high), printed the wrong
  prices and answered "updated" (python 3 of 5 in E0079-r14, both-when 2 of 5 in E0079-r16). In
  bash it saw each price before writing it. A script does the writes
  before the model reads any of them.
- Bash's own: quoting. luna in bash lost `'` or backticks in 4 of 5
  `calls_quoting_reply` trials (E0079-r13); in Python 0 of 5 (E0079-r14).
- The neutral harness line hurt haiku. Added trials (E0079-r22, E0079-r23, 10 each,
  bash): `big_json_read_by_shape` 7/10 against 10/10 on main's line,
  `awaiting_no_placeholder` 6/10 against 9/10; with r8 and r12, 9/13
  against 13/13 and 6/13 against 12/13. With no `jq '.[0]'` to copy,
  haiku printed the first item and cut it with `head -c`; looking at an
  order's keys, it found no customer field and asked instead of acting.

## Decision
By the rules set before r4:
- The harness line goes back to main's (E0079-r8 and E0079-r22 are worse
  than E0079-r12 and E0079-r23). Every arm above ran with it, so none is measured on the
  harness that would ship.
- both (66) and both-when (67) pass fewer `^calls_` trials than bash
  (69): not adopted. The gap is luna alone.
- python passes as many (70 against 69), loses no regression scenario,
  and costs fewer calls and tokens, but the rules excluded it before the
  run (skills written for commands). That premise is weaker than it
  read: only the caller's sources leave PATH, and a skill that names a
  source's tool names it as a tool, not as a command line. Whether to
  test python as the default, on main's harness, is a separate
  experiment, not a reading of this one.

The code is on branch `codemode-python` (7ad8557), not merged.

## Open
- python as the default: on main's harness line, with a check of the
  bulk-write risk above (a scenario where one wrong formula writes every
  row), and of skills and plugins that call a source.
- A line telling the model to print what a script wrote before it
  answers, if python goes on.
