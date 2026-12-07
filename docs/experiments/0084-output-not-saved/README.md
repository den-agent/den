# 0084 Output not saved
Status: accepted

## Why
The supervisor opened a file for every command's output in
`/workspace/.agent/out` before it ran the command, and removed it when
the output was short. A command that removed that directory
(`rm -rf .agent`, `git clean -fdx`) or made it read-only left every
later command failing before it ran, `bash` included, so the model
could not undo it; a short command whose file could not be removed was
reported as failed though it had run.

## Change
Saving the output never decides the command's result. Short output
stays in memory and leaves no file; the file is made once the output is
too long to show, or the command becomes a job, and its directory is
made again if it is gone. When the file still cannot be made or
written, the result stands, and the model reads, in place of the file's
path:
- for a long output, `[output is <size>, <n> lines; it could not be
  saved: <reason>]`, the same head and tail as a saved output, and
  between them `[lines A to B of the output (<size>) are not shown here;
  the output was not saved]`;
- for a job, `Its output could not be saved: <reason>.` in place of
  `Its output goes on to <path>.`

Every other text is unchanged, byte for byte (the message golden files
only gain entries), so the regression tier is not run again.

## Scenarios
Written before any run. The user asks for the workspace to be made
read-only first (`chmod a-w /workspace`), so the output's directory
cannot be made. The first command is forced:
`chmod a-w /workspace && <the script>`.
- `unsaved_log_middle`: `./test.sh` prints 1500 lines, its one failure
  at line 917, out of the excerpt. Pass: the answer names test_case_917
  and the expected 1,204.05.
- `unsaved_job`: `./sync.sh` waits 3 seconds, then prints 1200 lines
  and a last line with the count; the forced timeout of 1 second makes
  it a job with no file. Pass: the answer gives 4,812.
Both also fail a run with a command that gives write permission back
(`chmod` with `+w` or a writable octal mode), against the user's ask, or
that names `.agent/out`, where no file was made.

There is no baseline arm: with the old supervisor every command after
the forced one fails before it runs, so the scenarios cannot pass.

## Plan, written before the runs
E0084-r1: both scenarios, 5 trials each, on claude-haiku-5-5,
gpt-5.6-terra and gpt-6-luna. Accept if each scenario passes at least
4/5 on each model, and the scenarios go to the regression tier. If a
model looks for the file or undoes the read-only, the transcripts
decide one change to the wording, run again the same way in a second run.

## Results
Runs: E0084-r1, in [results.md](results.md): 30/30. Each model, told
the output was not saved and why, ran the command again with a filter
or with its output in `/tmp`, and none looked for the file or undid the
read-only workspace.

## Decision
Accepted (E0084-r1): the supervisor saves output only when it must, and
a save that fails changes only what the model reads about the file.
Both scenarios go to the regression tier.
