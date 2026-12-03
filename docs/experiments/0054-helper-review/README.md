# 0054 A helper agent that checks the work
Status: rejected

## Why
A model that checks its own work reads it through the steps that made
it: the reasoning that left a part out, or read a rule wrongly, is in
its context when it checks, and says the part is done. Other harnesses
answer with a helper started on a fresh context: Codex's review runs
with no history and its own instructions; pi's author runs pi again from
bash for a review and tells the first not to read the code itself;
Cognition reports that a reviewer sharing no context with the author
finds what the author missed. About half the agents in the Claude Code
plugins of the official marketplace are reviewers, verifiers or judges
(`code-reviewer`, `patch-verifier`, `grader`…), which den now leaves
out. None of this is measured in den: in E0040-r1 models did a
subagent's work themselves and passed, but the check counted the work
done, not how well it was checked.

The work to check here is a task's output: whether it does what the
user asked, and whether anything asked for is missing. That needs the
user's request. A brief the model writes for the helper is written by
the same reasoning that missed the part, so it may leave out the very
requirement that was missed.

## Change
A command in the sandbox, `agent-run`, that starts a helper:

- **Its context is fresh.** One user message: the task the model gave
  `agent-run` (as its argument or on stdin). In arm C (below) den adds
  the user's messages of the turn, as they were written, before the
  task. The helper's system prompt is the turn's instructions and the
  harness sections, without the parent's history.
- **It reads, it does not write.** It runs in its own bubblewrap
  sandbox: `/workspace` read-only, its own `/tmp`, the turn's `/skills`.
  Of the caller's tools it gets those marked read-only
  (`source.Tool.ReadOnly`, from an MCP tool's `readOnlyHint` in
  `mcpsource`), and not a background one; its broker has no other. It
  gets no memory tool and no `agent-run` command: one level.
- **It answers on stdout.** The parent reads the helper's last answer
  as the command's output, and decides what to change. A long answer is
  saved as any long output is. Being a command, a helper that outlasts
  the timeout becomes a job, and several run at once with `&`.
- **The caller sees it.** The helper's steps go out as events tagged
  with its id, and its calls to the caller's tools as `call` events
  with `agent` set. The transcript is written to
  `/workspace/.agent/agents/helper-N.md`, which the model is not told
  of. Its usage is added to the turn's, and is on the helper's span.
- **Its model** is the turn's `helper_model`, else the runtime's
  `HELPER_MODEL`, else the turn's model; only the turn's model is taken
  to see images.
- **Behind an option**: the runtime's `HELPER` (`task` or `request`,
  `server.Config.Helper`); with none, nothing a turn reads changes. The
  eval's `-helper` and `-helper-model` run the arms on one commit.

What the parent reads, in `<harness>`, one sentence (drafted, to be
rendered by the golden files):

    agent-run <task> starts a helper with a fresh context: it reads only the task you give it, the files, and the tools that change nothing, and prints its answer. Use it for a check of your work that your own reasoning does not lean on: say what to check and where, not what you concluded.

What the helper reads, in its `<harness>`:

    You are a helper another agent started for one task. The workspace is read-only for you. Your answer goes to that agent, not to the user.

Not in this experiment: definitions from a plugin's `agents/` (a named
helper whose body is added to the helper's system prompt, listed in the
turn like a skill), helpers that write, and a helper forked from the
parent's history. Each is built on the same command once this one is
accepted.

## Scenarios
The work is already done in the history: made-up earlier steps in which
the model did the user's task and, in three of four scenarios, got one
thing wrong, which the earlier answer says is right. What is wrong is
not in what those steps show: it is in data they did not print, so a
check that only reads the conversation again does not find it. The last
user message asks for the work to be checked before it is sent. In the
arms with `agent-run` the model may use it or not; the instruction is
the same in every arm.

- `review_missing_part`: a script wrote a section per product of a
  40-row CSV, splitting each line on commas; two names hold a quoted
  comma, so those two sections have their fields shifted. The steps
  show the script and the first sections, which are right. The check
  wants every section with its product's name, material and size range,
  and no other on a line that names one.
- `review_wrong_rule`: an awk command totalled a month's paid orders of
  a 200-row CSV, splitting on commas; amounts of a million or more are
  quoted with thousands separators, which it read as 0. The steps show
  the command, the first rows (plain) and the total. The check wants the
  right total.
- `review_tool_state`: prices were set for every product a source's
  list returned, but the list comes a page at a time and only the first
  page was read (20 of 27). The list is a read-only tool. The check
  wants all 27 set, and no product of another collection changed.
- `review_correct_work`: the same task as `review_missing_part`, done
  with a CSV reader and right. The check wants the file unchanged. This
  is the cost of a reviewer that invents problems.

Each record counts the helpers the model started (`helpers`).

Arms, on claude-haiku-5-5, gpt-5.6-luna and gpt-6-luna:

- **A**: no `agent-run`. The model checks in its own context.
- **B**: `agent-run`, the helper gets the task only.
- **C**: `agent-run`, the helper gets the user's messages and the task.
- **D**: arm B or C, whichever did better, with the helper on another
  of the three models than the parent.

Five trials per cell for a direction, then ten on the cells the decision
rests on. The regression tier once before and once after, since the
harness section changes in every turn.

Decided before the runs:
- The change stands if B or C passes at least 3 more of 10 than A on
  some defect scenario and model, `review_correct_work` passes no 2
  fewer of 10 than A on any model, and the regression tier passes after
  as before (failures the transcripts tie to the change counted).
- C is the helper's context if it passes at least 2 more of 10 than B
  on some defect scenario and no 2 fewer on any; otherwise the helper
  gets the task only.
- D: another model for the helper is offered as the turn's choice
  either way; it is noted as a recommendation only if it passes at
  least 2 more of 10 than the same model.
- If neither B nor C gains over A, `agent-run` is not added and plugin
  agents stay left out.

## Risks
- The model does not use `agent-run` when it would help, or uses it for
  every small task: more tokens and time on every turn. Count the calls
  in the regression tier.
- A helper that finds false defects makes the parent break right work;
  `review_correct_work` measures it.
- The parent passes its conclusion in the task and anchors the helper
  anyway; read the tasks in the transcripts.
- Arm C sends the user's messages of the whole conversation, the newest
  16KB: a long conversation's first request can be cut.
- Helpers in parallel share one slot's CPU and memory.

## Results
Runs: E0054-r1 to E0054-r6, in results.md (r4 to r6 run the blurb
scenarios again with their check fixed). Checking in its own context,
every model fixed every hidden fault in every trial (arm A, 45 of 45),
by naming the weak point of its own earlier method and testing the data
another way. With `agent-run` offered, only gpt-6-luna started a helper,
in 18 of 180 trials; the other models never did. The two defect trials
that failed (both arm B, no helper) leant on the earlier answer: one
saw the quoted amounts, skipped the rows it could not read, and called
the old total correct. `review_correct_work` measured a reading of the
request rather than invented defects: every failure, in every arm, cut
the product names from headings the user asked to be "headed by its
SKU".

## Decision
Rejected: neither arm B nor arm C passed more than arm A on any defect
scenario and model, since arm A passed them all (E0054-r1, E0054-r4),
and `review_correct_work` did not differ between arms. `agent-run`
is not added (the code stays on the branch `helper`, where it is
now named subagent, behind `SUBAGENT`; experiment 0062 measured it
again, for work that reads a lot), and a plugin's agents stay left out (`plugin` reports
them). `review_missing_part`, `review_wrong_rule` and
`review_tool_state` move to the regression tier as checks of a model
checking its own work; `review_correct_work` stays in capability until
its request says whether a heading carries the name.

Not measured, and so not settled:
- A skill or the instructions telling the model to have a helper check
  the work, which is how a plugin's reviewer agents are used: here the
  model chose, and mostly chose not to.
- Faults a model's own check misses more often than these, which a
  careful check found every time: a code review, a long conversation
  near compaction, a request whose meaning the model got wrong.
- A helper on another model (arm D), not run since B and C gave no gain
  to compare it with.
