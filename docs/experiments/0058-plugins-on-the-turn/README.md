# 0058 A plugin on the turn, placed whole under /skills
Status: accepted

## Why
A caller that sends a plugin's skills one by one sends each skill's own
directory and nothing else. Plugins keep code their skills share at the
plugin's root and reach it by `${CLAUDE_PLUGIN_ROOT}`, by a path relative
to the skill, or through another skill's files. In a survey of the
official Claude Code marketplace (2026-12-03), 16 plugins reach files
outside their own skill, and 34 use the variable. Sent one by one, those
skills point at files the sandbox does not have.

## Change
A turn takes plugins: each a name, the digest of its bundle (the
plugin's files with a manifest, `plugin.Pack`) and its skills' catalog
lines. The skills are listed as `plugin:skill`. The first load of one
places the whole plugin at `/skills/<plugin>`. The skill tool's result
names the skill's directory in it, as for any skill, and fills in
`${PLUGIN_ROOT}` and `${SKILL_DIR}` (which the reader made of Claude
Code's variables) in the SKILL.md it returns, as Claude Code does.

What the model reads differs from today only on a turn with a plugin's
skill. There, the `<skills>` sentence on where a skill's files are reads:

    -A loaded skill's files are in /skills/<name>, or /skills/<group>/<name> for a skill named <group>:<name>, which is read-only.
    +A loaded skill's files are under /skills, in the directory the skill tool's result names, and are read-only.

A turn without one reads the same bytes as before.

## Scenarios
One plugin, `acme` (Claude Code's layout, read and packed as a caller
does), whose skills share a script at the plugin's root. The script
prints an id made from a hash of the CSV, which the model cannot work
out without running it; each check wants that id in the answer.

- `plugin_root_script`: the skill runs `${CLAUDE_PLUGIN_ROOT}/scripts/summary.py`.
- `plugin_relative_script`: the skill runs `../../scripts/summary.py`,
  "relative to this skill's directory".
- `plugin_sibling_file`: the skill says to follow
  `../invoice-summary/SKILL.md`, whose text names the root by the
  variable. The file read with bash is not filled in, only the skill
  tool's result is, so the model reads `${PLUGIN_ROOT}` there as it is.

Models: claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna. Five trials each.

Decided before the runs:
- The change stands if every scenario passes at least 4 of 5 on every
  model. The regression tier is not run: no scenario in it sends a
  plugin, so its prompts are unchanged.
- If `plugin_sibling_file` alone fails, the change stands and the open
  point is recorded: what to do with the variable in a file the model
  reads with bash (fill it in when the plugin is placed, or leave it).
- If `plugin_root_script` or `plugin_relative_script` fails, the
  sentence or the result is reworked before the change merges.

## Risks
- Two places for a skill's files (`/skills/<name>` and somewhere under
  `/skills/<plugin>`) on a turn with both kinds: the sentence now
  defers to the skill tool's result, which names the directory either way.
- A model that cds into the skill's directory to run a relative path
  then passes the CSV's path relative to the wrong directory.

## A plugin's bin (E0058-r2)
A plugin's `bin` directory is on PATH, after the system's commands and
the sources', from the start of a turn: it is there once one of the
plugin's skills is loaded. Nothing is added to what the model reads; the
skills name their commands. One scenario, on a plugin of its own so the
other three keep their catalog:

- `plugin_bin_command`: the skill says to run `acme-report <csv>`, a
  command in the plugin's `bin` that runs the script at its root.

Decided before the run: `bin` stands if the scenario passes at least 4
of 5 on every model; otherwise, before any wording is added, the
transcripts say whether the command was not found or not tried.

## Results
Runs E0058-r1 and E0058-r2 (results.md): 45/45 and 15/15, every
scenario 5/5 on every model.

- The variables filled in and the plugin placed whole work: every trial
  of `plugin_root_script` ran the script at the plugin's root, and every
  trial of `plugin_relative_script` ran it by the path relative to the
  skill.
- A sibling skill's file: in 14 of 15 trials the model loaded it with
  the skill tool by its name and read it filled in. In one it read the
  file with bash, took `${PLUGIN_ROOT}` for the skill's own directory,
  and the call failed. It found the script with one `find` and passed.

## Decision
Accepted as proposed, by the rule decided before the run: every scenario
passed at least 4 of 5 on every model.

- The variables stay filled in only in the skill tool's result. A file
  read with bash shows them as they are. That cost one failed call in
  one trial of 15, which does not justify rewriting a bundle's files when
  it is placed. Open, for a real plugin to show: a script or reference
  file, not a SKILL.md, that names the variable.
- The three scenarios are in the regression tier.

A plugin's `bin` (E0058-r2): 15/15, every trial ran the command, by its
bare name or by the full path `command -v` gave. It stands as built, with
no word added to what the model reads, and `plugin_bin_command` is in
the regression tier.
