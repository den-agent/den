# 0037 Skills in a group
Status: accepted

## Why
Skills published together, such as a plugin's, name each other as
`group:name` ("follow the finance:invoice-summary skill"). A turn's
skill names allowed no colon, so a caller that imports them had to
rename each skill and rewrite every reference to it: a new digest, and
files a reviewer cannot compare with what was published.

## Change
A turn may name a skill `group:name`. Its SKILL.md gives `name`; it is
mounted at `/skills/group/name`; the catalog line and a
`<chosen-skills>` block use the full name and the directory. A skill
may not be named as a group of the same turn. Only a turn with a
grouped skill reads one more sentence in `<skills>`, after the first:

    A skill named <group>:<name> is in /skills/<group>/<name>.

A turn without one reads byte for byte what it read before (the
conformance and prompt golden files do not change), so no other
scenario can move.

## Scenarios
`skill_group_read` (a grouped skill found and followed) and
`skill_group_named` (a grouped skill that names another of its group,
which must be read and followed too), ten trials on claude-haiku-5-5,
gpt-5.6-luna and gpt-6-luna: first without the sentence (the template
line removed), then with it.

Decided before the runs:
- Groups are accepted if, with the sentence, each scenario passes at
  least 8 of 10 on every model.
- The sentence is kept only if it adds at least 3 passes of 20 on some
  model over the runs without it; otherwise it goes, as words the
  models do not need (the catalog name and `ls /skills` may be enough).

## Risks
- A model reads `/skills/<group>` as a skill and looks for its
  SKILL.md there.
- A model writes the path with the colon, `/skills/group:name`, from
  the catalog line, and gives up when it is not there.

## Results
Runs: E0037-r1 and E0037-r2, in results.md. Every model found and
followed grouped skills with and without the sentence; without it,
most trials first tried the path with a colon.

## Decision
Groups are accepted: with the sentence every scenario passed at least
8 of 10 on every model (E0037-r2).

The sentence does not meet its own rule: it added 2 passes of 20 on
claude-haiku-5-5 and 1 on gpt-6-luna (E0037-r1, E0037-r2), short of 3.
The rule measured passes only, and what the sentence changed is cost:
without it nearly every trial on the two gpt models first read a path
with a colon and searched for the skill, about twice the calls. 0038 measured that, on
fresh trials, and kept it.
