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
