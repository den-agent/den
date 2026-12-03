# 0042 Skills loaded on demand, with a skill tool
Status: accepted

## Why
A turn's skills were all on the runtime before the turn ran: the
catalog's lines came from each bundle's `SKILL.md`, and `/skills` was
mounted when the sandbox started. A runtime that starts empty for each
conversation, such as a microVM per session, fetched every skill of the
catalog on the first turn, up to the catalog's budget of about 90, when
most conversations use one skill or none. A skill the runtime lacked and
could not fetch cost the turn a refusal and an upload.

## Change
The caller sends each skill's catalog line with the turn (`when`, and
`requires`), so nothing is fetched to list it. The model loads a skill
with a new tool, `skill`, given the skill's name. The runtime asks the
caller for a URL when it lacks the bundle, fetches it, and places the
skill read-only under `/skills`, in the running sandbox. The result is
the skill's `SKILL.md`:

    [loaded into /skills/<name>; the paths in its SKILL.md are relative to it]
    <SKILL.md>

What the model reads changes in three places.

`<skills>`, its first sentences:

    -Each directory in /skills is a skill: instructions, often with scripts, for one kind of task. Before a task that fits one of the skills below, read its SKILL.md and follow it; its paths are relative to its directory. /skills is read-only.
    +Each skill below is instructions, often with scripts, for one kind of task. Before a task that fits one of them, load it with the skill tool and follow the SKILL.md it returns. A loaded skill's files are in /skills/<name>, which is read-only.

(For a turn with a grouped skill, ", or /skills/<group>/<name> for a
skill named <group>:<name>" after `/skills/<name>`, in place of the
sentence it had.)

The tool's description: "Load one of the skills listed in <skills>. The
result is its SKILL.md, and its files are then in /skills/<name>."

`<chosen-skills>`:

    -The user chose these skills for this message. Read each SKILL.md before you start, and follow it:
    -- /skills/finance-report/SKILL.md
    +The user chose these skills for this message. Load each with the skill tool before you start, and follow it:
    +- finance-report

A skill loaded in an earlier turn is loaded again before the next turn's
first command, so its scripts are where the history left them.

## Scenarios
Every scenario with skills: `^(skill_|dialect_)`, 22 of them, five
trials on claude-haiku-5-5, gpt-5.6-luna and gpt-6-luna, before
(E0042-r1: the code before the change) and after (E0042-r2). The checks
do not change: `reads` counts a tool result that shows a skill's
`SKILL.md`, whichever tool showed it.

Decided before the runs:
- The change stands if no scenario on any model passes 2 or more fewer
  of 5 after than before, once the transcripts of each drop are read.
  A drop whose failures also occur before, or are the check's, is noise
  and recorded as such.
- A drop that the transcripts tie to the change (a skill not loaded, a
  path read before loading, the skill tool misused) gets one general
  change of wording, run once on fresh trials of every scenario; what
  still fails is recorded as uncertain, not ground on.

## Risks
- A model that reads `/skills` with bash, as it did before, finds an
  empty directory and concludes there is no skill.
- A model loads a skill to see what it is, where it read only the
  catalog before: more calls, more context.
- A skill longer than 64KB is cut in the result, where `cat` showed 4KB
  and saved the rest.

## Results
Runs: E0042-r1 (before), E0042-r2 (after) and E0042-r3, in results.md.
Every model loaded skills with the tool where it had read them with
`cat`, at about the same number of calls a trial. Three cells went down
and three up, none by 2 or more of 5 except gpt-6-luna on
`skill_instructions_win`, whose two failures are the model's known
withholding of a report (0033), after it loaded and ran the skill. The
one regression failure, claude-haiku-5-5 on `dialect_file_tools`, looked
for the workspace's data in the skill's directory; ten more trials
passed (E0042-r3).

## Decision
Accepted, by the rule decided before the runs: no drop the transcripts
tie to the change. `skill_chosen_input_missing` and `skill_chosen_two`
passed every trial on every model in E0042-r2 and move to the
regression tier.

Uncertain: the result's "the paths in its SKILL.md are relative to it"
is true of the skill's own files, not of data a skill names, which is
the mistake of E0042-r2's one regression failure. It stays as it is
until a run shows it more than once; a fix would say whose files the
directory holds rather than add a rule.
