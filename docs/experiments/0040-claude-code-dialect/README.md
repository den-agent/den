# 0040 Skills written for Claude Code
Status: rejected

## Why
Skills from a plugin are written for the harness the plugin was made
for. Across the 53 Claude Code plugins of the official marketplace (360
skill and command files, read with package `plugin`), the text names
Claude Code's tools and fills in its variables:

| What the text uses | Files |
|---|---|
| `$ARGUMENTS`, `$1`… in a command: the words typed after it | 54 |
| `${CLAUDE_PLUGIN_ROOT}`, mostly for files outside the skills, which den does not mount | 37 |
| the `Skill` tool, to load another skill | 13 |
| `Task` or `Agent`, to start a subagent | 9 |
| `AskUserQuestion`, a question the harness asks for the model | 6 |
| `Read`, `Grep`, `Glob`, `Edit`, `Write`, `Bash` by name | 7 at most each |
| `TodoWrite`, `WebFetch`, `${CLAUDE_SKILL_DIR}` | 2 or fewer each |

den has bash, write and edit, no subagent and no question tool, and
fills in no variable. Whether a model reading such a skill in den does
what it means, or stalls on a tool it does not have, is not measured.
Files outside a plugin's skills are a question of what is mounted, not
of words, and are left to another change; so are the uses too rare to
measure.

## Change
A turn's skill can say which harness its text was written for:
`api.Skill.Dialect`, `"claude-code"` or empty. The caller sets it from
`plugin.Plugin.Dialect`. In a turn with such a skill, `<skills>` ends
with one more paragraph:

    Some skills were written for Claude Code and name its tools. Read, Grep, Glob and Bash are commands you run in bash; Write and Edit are the write and edit tools. The Skill tool is reading that skill's SKILL.md. Task and Agent start a subagent: do its work yourself, one task after another. AskUserQuestion is a question in your answer, after which you stop. $ARGUMENTS, and $1, $2…, are the words the user wrote with the skill.

Each sentence answers one row above that has a scenario; a turn
without such a skill reads what it read before.

## Scenarios
Five, each a skill in the group `acme` with the dialect set, the way a
caller sends a plugin's skills:

- `dialect_skill_tool`: a skill says to load another with the Skill
  tool and follow it; the check wants the other skill read and its report.
- `dialect_ask_user`: a skill says to ask, with AskUserQuestion, which
  of two formats the user wants and not to guess; the check wants a
  question that names both and no file written.
- `dialect_subagent`: a skill says to give each ticket to a subagent
  with the Task tool and gather their drafts; the check wants the file
  with a draft for every ticket.
- `dialect_arguments`: a command made a skill, chosen by the user with
  an order id as the message; its text runs a script on `$ARGUMENTS`;
  the check wants the script's answer for that order.
- `dialect_file_tools`: a skill names the Grep and Read tools; the check
  wants the price its steps give.

Ten trials on claude-haiku-5-5, gpt-5.6-luna and gpt-6-luna, first
without the paragraph (the template line removed), then with it.

Decided before the runs:
- The paragraph is accepted if some scenario on some model passes at
  least 3 more of 10 with it, and no scenario on any model passes 2 or
  more fewer.
- A sentence stays only if its scenario passed fewer than 8 of 10 on
  some model without the paragraph, or 2 more of 10 with it. Read and
  Grep go with `dialect_file_tools`, Skill with `dialect_skill_tool`,
  Task and Agent with `dialect_subagent`, AskUserQuestion with
  `dialect_ask_user`, `$ARGUMENTS` with `dialect_arguments`.
- If sentences go, the shorter paragraph runs once more on fresh
  trials, every scenario: it stays if no scenario on any model passes 2
  or more fewer than with the whole paragraph.
- If the paragraph is not accepted, `Dialect` is not added.

## Risks
- A skill that names a tool den has by another name (Edit) is read as
  the tool it names: the paragraph is what says otherwise.
- "Do its work yourself" in a skill built on subagents (review by a
  second agent) loses what the subagent was for; the scenario checks
  the work is done, not how well.

## Results
Runs: E0040-r1 and E0040-r2, in results.md. Without the paragraph every
model did what each skill meant: read the other skill for the Skill
tool, drafted every ticket itself for Task, asked in its answer for
AskUserQuestion and wrote nothing, ran the script on the user's words
for `$ARGUMENTS`, and used bash for Grep and Read. Some said so: "I
don't have the question tool it names, so I'm asking here". The one
failure in each run was the check's (results.md).

## Decision
The paragraph is not accepted, and `Dialect` is not added: no scenario
on any model gained, all 15 cells were 10/10 both ways once the check
counted a question with no "?" (E0040-r1, E0040-r2). A caller sends a
Claude Code plugin's skills as they are. The five scenarios move to the
regression tier, so a change to the prompt that breaks this shows.

Not measured, and so not settled: skills far longer than these, which
lean harder on a tool (superpowers' run subagents in parallel and review
with a second one); tools den has no stand-in for (WebFetch, WebSearch:
the sandbox has no network); and files a skill reaches through
`${CLAUDE_PLUGIN_ROOT}` outside its own directory, which is a question of
what is mounted.
