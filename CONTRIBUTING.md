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

This is what CI runs. It includes `go test ./eval` without `-models`,
which plays every eval scenario's reference solution and wrong solution
through the real harness and sandbox, with no model and no key.

## Changes to what the model reads

A pull request needs an experiment (`docs/experiments/`) when it changes
what the model reads or what its calls do: the harness section, a tool's
description or schema, a tool result or error text, which tools a turn
offers, or how the loop treats a call. A diff in the golden files
(`agent/testdata/`, `server/testdata/`, rewritten by
`go test ./agent ./server -update`) is the sign.

[How den is measured](https://den-agent.github.io/harness/eval/) has the
rule, the path from idea to merge and what does not go in den;
[Writing a scenario](https://den-agent.github.io/harness/eval/scenarios/)
and [Running and comparing](https://den-agent.github.io/harness/eval/running/)
the rest. [docs/experiments/README.md](docs/experiments/README.md) has the
layout and templates.

## Docs

The docs site is `docs/` (Astro). A pull request that changes a flow, a
rule or a limit updates its page in the same pull request; a design
decision goes in the Design pages. `docs/README.md` says how to run it.

## Commits

One short line saying what changes, in English, with no body: the
pull request description and the experiment hold the rest.
