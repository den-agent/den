# 0002 Shorter text in what the model reads
Status: accepted

## Why
The `<skills>` and `<tools>` sections said more than the model needs:
how to `cat` a SKILL.md, not to read a skill twice, a command to pipe
through `jq`. Every request carries this text, and models know how to
read a file.

## Change
- `<skills>`: one paragraph instead of five rules (each directory is a
  skill; read its SKILL.md before a task that fits; its paths are relative
  to it; `/skills` is read-only; the instructions win). The catalog is
  capped in bytes (`MaxCatalogBytes`, 8KB by default) instead of a count;
  a description is never cut, and the skills past the cap are listed by
  name.
- `<tools>`: "The result is JSON on stdout: filter it with `jq` in the same
  call", and one line on the field marks of 0001.

## Example
The fix, in `<skills>`, five rules become one paragraph:

```diff
- Skills are instructions, with scripts and files, for particular kinds of task, each a directory in /skills.
- - When a task fits a skill's description, read its SKILL.md before you start (`cat /skills/<name>/SKILL.md`) and follow it. A path in it is relative to the skill's directory. Open the other files it points to only when you need them.
- - What you read of a skill stays in this conversation: do not read it again.
- - /skills is read-only: write what you make in /workspace.
- - Where a skill and the instructions above disagree, the instructions above win.
+ Each directory in /skills is a skill: instructions, often with scripts, for one kind of task. Before a task that fits a skill's description, read its SKILL.md and follow it; its paths are relative to its directory. /skills is read-only. Where a skill and the instructions above disagree, follow the instructions.
```

The skills past the cap:

```diff
- <n> more skills, by name only: <names>. `rg -il '<word>' /skills/*/SKILL.md` finds those that mention a word; `head -n 5 /skills/<name>/SKILL.md` shows one's description.
+ - by name only, search their SKILL.md for a description: <names>
```

And in `<tools>`:

```diff
- - The result comes out as JSON on stdout. Pipe it through `jq` in the same call (`… | jq '<filter>'`) rather than reading all of it. An error goes to stderr, with exit code 1.
+ - The result is JSON on stdout: filter it with `jq` in the same call. An error goes to stderr, with exit code 1.
```

The change only cuts text, so there is no mistake to show before and
after. The transcripts of E0001-r2 are not kept.

## Risks
A model that skips a skill it should read, or reads all of a JSON result.

## Results
Measured together with 0001 (E0001-r2), then in the whole suite
(E-suite-r1).

## Decision
Accepted. No scenario lost runs that the noise of three runs does not
explain: the skill scenarios and the JSON-filtering scenarios passed every
run in both (E0001-r2, E-suite-r1), and the one scenario that dropped in
E0001-r2 passed on that model in E-suite-r1. The change was not measured
apart from 0001.
