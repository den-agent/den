# Contributing to den

den is a harness: most of what it does is decide what a model reads and
what its calls do. A change there can make every product on den better or
worse in ways the unit tests cannot see, so those changes are measured
with real models before they merge. Everything else is an ordinary pull
request.

## Setup

Linux, Go (the version in `go.mod`), `bwrap`, `rg` and `jq` on the
path, and golangci-lint v2.15.0. Then:

```sh
golangci-lint run ./...
go vet ./...
go test -race ./...
```

`golangci-lint fmt ./...` formats the code (gofumpt). `.golangci.yml`
says why the linters it leaves out are left out. A `//nolint` names its
linter and gives the reason.

`git config core.hooksPath .githooks` runs the first two, and gitleaks,
on the pushed commit before each push.

This is what CI runs. It includes `go test ./eval` without `-models`,
which plays every eval scenario's reference solution and wrong solution
through the real harness and sandbox, with no model and no key.

## Changes to what the model reads

A pull request needs an experiment (`docs/experiments/`) when it changes
what the model reads or what its calls do: the harness section, a tool's
description or schema, a tool result or error text, which tools a turn
offers, or how the loop treats a call. A diff in the golden files is the
sign: the system prompt and the history's view, and in each package's
`testdata/messages.golden` every other text it shows the model, rewritten
by `go test ./agent ./server ./sandbox ./cmd/agent-tool ./client/... -update`,
and the end-to-end cases', rewritten by `go test ./e2e -update`.
Text the model reads is a template in `server/prompts/`, or a constant or
function named `msg...` that the package's `messages_test.go` renders; a
test fails on a `msg` name it leaves out. A change to the golden files is
a new harness version (`harness.Version`), which every assistant message
and eval trial names.

[How den is measured](https://den-agent.github.io/den/eval/) has the
rule, the path from idea to merge and what does not go in den;
[Writing a scenario](https://den-agent.github.io/den/eval/scenarios/)
and [Running and comparing](https://den-agent.github.io/den/eval/running/)
the rest. [docs/experiments/README.md](docs/experiments/README.md) has the
layout and templates.

## Tracing

Every operation that crosses a process or takes noticeable time is a span,
so one trace follows a turn from the caller's request through the model
calls and tool calls and back into the caller's handlers:

- **A new operation gets a span** through `telemetry.Start` and
  `telemetry.End`: a request, a model call, a tool call, a transfer, a
  process that starts. Name it as the GenAI semantic conventions do where
  they have a name (`invoke_agent`, `chat`, `execute_tool`), and as a short
  verb and object otherwise (`open workspace`). Its attributes come from
  `semconv`, or from `telemetry/attributes.go` for den's own.
- **Outgoing HTTP goes through `telemetry.Transport`**, and a new endpoint
  through `telemetry.Handler`, so the trace context crosses every hop.
- **A context is passed on, never replaced.** Work that must outlive a
  cancelled request takes `context.WithoutCancel(ctx)`, not
  `context.Background()`, so it stays in the trace.
- **Logs go through the `*Context` methods** of `slog.Logger`, so a line
  carries its `trace_id`.
- **No content in a span**: no message, prompt, tool input or output (the
  error a caller's tool returns counts as output), key, or URL query.
  `server/trace_test.go` checks the turn's tree and this rule; a new span
  in a turn belongs in it.

## Docs

The docs site is `docs/` (Astro). A pull request that changes a flow, a
rule or a limit updates its page in the same pull request; a design
decision goes in the Design pages. `docs/README.md` says how to run it.

### Flows and rules: written in the docs, traced in the code

What den does is written once, in `docs/registry/` (one YAML file per
group, conventions in its README): each flow's
numbered main steps, its alternates (`A1`, ...) and exceptions (`E1`,
...), and the rules (`R-LOOP-03`) with why they hold. The design pages
show them with `<Flow id="..." />` and `<Rules ... />`. The code does not
repeat them; it points at them:

- The doc comment of each function that runs part of a flow names it:
  `// run is F-TURN-01's steps 6 to 10.`
- Inside it, a comment marks where a step or a branch starts: `// 3.`,
  `// A2`, `// E4, E5`, with a rule where one is enforced
  (`// A3 · R-LOOP-03`). A word of what the code does is fine; why it is
  so belongs in the registry or the design page, not in the comment, and
  neither do experiment numbers (`go test ./docs` fails on one outside
  `eval/`). A function that names a flow keeps in its doc only what the
  registry does not say: what it takes, returns and fails with.
- A test names what it covers above its `func Test`:
  `// F-TURN-01 E5, E11.`
- The registry names numbers from the code (`{agent.maxCuts}`,
  `{server.maxBody|bytes}`), never copies them.

`go test ./docs` fails when an id is unknown, a step or branch of a
`done` flow is not marked in the code, or a flow's page does not show it;
`go test ./docs -v` lists the exceptions no test names yet. A new flow is
added to the registry with `status: planned` first.

## Commits

One short line saying what changes, in English, with no body: the
pull request description and the experiment hold the rest.
