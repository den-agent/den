# 0021 write and edit as commands in bash
Status: rejected

## Why
write and edit are tools beside bash (0003), so a change to a file is a
call of its own: it cannot be chained with the step that checks it
(`edit ... && pytest`), run in a loop over the files `rg -l` finds, or
piped. As commands in bash they could be, with fewer calls for the same
work. What made the tools win in 0003 was not that they are tools but
that their text reaches the file unescaped; a quoted heredoc
(`<<'EOF'`) does that too, if what goes in it needs no escaping of its
own.

## Change
An ablation arm, `<scenario>:cmd`: bash is the only tool, and
`sandbox.Config.FileCommands` puts `write` and `edit` in
`/run/agent/files`, ahead of the system's own on PATH (util-linux has a
`write`). They are the supervisor's binary under the command's name, and
make the change with the same code as the tools. The code was not kept
once the experiment was rejected; this section is what it did.

```
write app.py <<'EOF'          the whole file from stdin; parent dirs made
...
EOF
edit settings.py <<'EOF'      SEARCH/REPLACE blocks, all made or none
<<<<<<< SEARCH
TIMEOUT = 30
=======
TIMEOUT = 45
>>>>>>> REPLACE
EOF
```

- **Output.** stdout is the `diff -u` of the change, so it can be piped or
  saved, and the model sees what really landed (a loose match, a lost
  backslash). Notes go to stderr: `wrote N bytes to PATH` for a new file,
  that a SEARCH text matched only loosely, and every error, in the edit
  tool's words with old_text and new_text named after the blocks.
  write refuses an empty stdin, since a forgotten heredoc would empty the
  file.
- **Blocks.** aider's SEARCH/REPLACE format, which models have seen. A
  block's lines are whole lines; a block with an empty REPLACE deletes
  them, line breaks included. Anything but blank lines outside a block
  is an error, so a block is never half read.
- **Prompt.** The harness section's first line names bash alone, and a
  `Files` section after `Commands` gives both commands, the block format,
  the quoted delimiter, and chaining and loops.
- **Eval.** Every `edit_` scenario gets the arm, and its reference and
  wrong solutions play through the commands (`asCommands`). A new
  capability scenario, `edit_same_change_many_files`, makes one change in
  five configs, one of which differs, beside a key with the same suffix.

## Example
The change, in the `:cmd` arm's system prompt (not kept); the write and
edit tools leave the tool list:

```diff
-You work in a Linux sandbox through 3 tools: bash, write and edit.
+You work in a Linux sandbox through one tool: bash.
 …
+Files
+- `edit PATH` changes part of a file, and prints the diff of the change. Give it one or more blocks on stdin:
+  edit settings.py <<'EOF'
+  <<<<<<< SEARCH
+  …
+- Quote the heredoc's delimiter (`<<'EOF'`), so the shell leaves `$`, backticks and backslashes as they are. …
+- They are commands like any other: chain one with the next step (…), or run it in a loop over files.
```

Before, with the edit tool, gpt-5.6-terra (E0021-r2,
`edit_quoted_block:edit`, trial 1) replaced the function in one call,
byte for byte:

```text
> edit {"path":"/workspace/deploy.sh","old_text":"notify() {…","new_text":"notify() {…"}
edited /workspace/deploy.sh
Updated `deploy.sh` so that only the `notify` function was replaced with the provided content. …
```

After, with bash alone (`edit_quoted_block:cmd`, trial 1), it wrote a
Python heredoc instead of the edit command. The bytes literal lost a
level of backslashes (`${msg//\"/…}` became `${msg//"/…}`), and its
check compared the file with the same literal:

```text
$ python3 - <<'PY'
…
    -d "{\\"text\\": \\"${msg//\"/\\\\\"}\\", \\"channel\\": \\"${channel}\\"}"
…
PY
$ python3 - <<'PY'
…
assert actual == expected, (actual, expected)
…
notify function matches the requested bytes exactly.
Updated `deploy.sh`: the `notify` function now matches the provided content exactly, with no other changes made.
```

## Risks
- **An unquoted delimiter** (`<<EOF`) lets the shell expand `$`,
  backticks and backslashes in the content: the escaping layer 0003
  removed, back again, and the result looks right in the diff only to a
  careful reader.
- **A prior lost.** Models have seen str_replace as a JSON tool far more
  than SEARCH/REPLACE in a heredoc; Claude models may do worse than GPT
  models, or the reverse.
- **More context.** A diff on every edit and every rewrite is longer than
  `edited PATH`.
- **Not measured here:** a source named `edit` would be shadowed by the
  command (the server does not refuse it yet), and the trace has no span
  of its own for a change, only the bash call it was in.

## Results
Runs: E0021-r1 (both models; gpt mostly lost to the gateway) and
E0021-r2 (gpt again), in results.md. Pass rate, calls and how each trial
changed the files, in both arms.

## Decision
Rejected. The commands themselves did what 0003 feared they would not:
in every trial that used them the delimiter was quoted, no block was
misread and no edit failed, and haiku chained each edit with its check in
one call, with fewer calls where the change was several small ones
(E0021-r1). But without the edit tool in the list, gpt-5.6-terra mostly
did not use the edit command: it wrote Python heredocs as it does with
bash alone, and failed the same two ways 0003 recorded, a lost level of
backslashes and lost CRLF endings (E0021-r2). A tool in the list is what
steers that model to the safe path; a section of the system prompt does
not. Uncertain: a stronger steer in the section ("change files with edit,
not Python or sed") was not tried, nor offering the commands beside the
tools, which gives two ways to make the same change. Neither scenario
tested a loop over files: in the one made for it, both arms used one
`sed -i` or one Python script.
