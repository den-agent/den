# 0058 A plugin on the turn, placed whole under /skills: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0058-r1 | 2026-12-03 | The change as proposed | uncommitted, on c5d4d2a | claude-haiku-5-5, gpt-5.6-luna, gpt-6-luna; 5 trials | `^plugin_` (3) | 45/45 |
| E0058-r2 | 2026-12-03 | A plugin's `bin` on PATH | uncommitted, on c5d4d2a | the same | `plugin_bin_command` | 15/15 |

Transcripts: `eval/out/E0058-r1/` and `r2/` on the machine that ran them.

## E0058-r1

```
capability: passes some of the time; measured over several trials
scenario                claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
plugin_root_script      5/5               5/5           5/5
plugin_relative_script  5/5               5/5           5/5
plugin_sibling_file     5/5               5/5           5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             capability
claude-haiku-5-5  15/15 100% [80-100], every trial 3/3
gpt-5.6-luna      15/15 100% [80-100], every trial 3/3
```

From the transcripts:

- In 14 of the 15 trials of `plugin_sibling_file`, the model loaded the
  other skill with the skill tool, by its name, instead of reading
  `../invoice-summary/SKILL.md` with bash, so it read the variables
  filled in.
- In one (gpt-6-luna, trial 4) it read the file with `cat`, saw
  `${PLUGIN_ROOT}` as it is, and ran the script under the skill's own
  directory. That call failed. It then listed `/skills/acme`, found the
  script, and ran it from there: one failed call, and the trial passed.
- No trial of `plugin_relative_script` passed the CSV's path relative
  to the wrong directory: every model ran the script by its full path
  from `/workspace`.

## E0058-r2

```
capability: passes some of the time; measured over several trials
scenario            claude-haiku-5-5  gpt-5.6-luna  gpt-6-luna
plugin_bin_command  5/5               5/5           5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model             capability
claude-haiku-5-5  5/5 100% [57-100], every trial 1/1
gpt-5.6-luna      5/5 100% [57-100], every trial 1/1
gpt-6-luna        5/5 100% [57-100], every trial 1/1
```

From the transcripts: every trial ran the plugin's command. 7 of 15
first checked it with `command -v`; 2 of those (gpt-5.6-luna) then ran
it by the full path `command -v` printed, the rest by its bare name. No
trial got "command not found".
