# Flows and rules

den's flows and rules: the one place they are defined, one file per
group (or a few groups), all read together.

A flow is something den does from a trigger to an end: a turn, a step of
the loop, a tool call. Its main flow is numbered steps; an alternate (A1,
A2, ...) still reaches the flow's end another way; an exception (E1, E2,
...) ends it without. `at` is the main step a branch leaves from.

The code names a flow in the doc comment of each function that runs part
of it (`// run is F-TURN-01.`), and marks inside the function where a step
or a branch starts: `// 3.`, `// A2`, `// E4, E5`. A test names what it
covers in a comment: `// F-TURN-01 E5, E7.`. `go test ./docs` checks that
every id exists, every step and branch of a `done` flow is marked in the
code, and every page that names an id has it. A design page shows a flow
with `<Flow id="F-TURN-01" />` and rules with `<Rules ids={[...]} />`.

A rule (R-GROUP-nn) is a limit or an invariant several places rely on, with
why it holds. Code cites it where it is enforced (`// R-LOOP-03`).

- Ids are never reused. A flow, branch or rule that goes stays with
  `status: retired`.
- Text is Markdown (inline). It does not copy a number from the code: it
  names it, as {agent.maxCuts} or {server.keepalive}, and the generator
  reads the value (package dir, then a constant or a package variable with
  a constant value). `|bytes` reads a number as a size.
- `error` is an api.Code* value (a refusal before the stream), `stop` an
  agent.Stop* value, `result` a field of the turn's result.
- status: planned | done | retired.
- A group's `order` places it on the flows page.
- Experiments and runs (`E0029-r1`) are cited here and on the pages, never
  in a Go comment: `go test ./docs` fails on one outside `eval/`.

