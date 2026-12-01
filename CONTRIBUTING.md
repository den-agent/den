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

## Which pull requests need an experiment

A pull request needs an experiment (`docs/experiments/`) when it changes
what the model reads or what its calls do:

- the harness section, a tool's description, its input schema or the
  lines that list it,
- a tool result, a message, an error's text or a note the model sees,
- which tools a turn offers,
- how the loop treats a call: retries, limits, what ends a turn.

The golden files hold what the model reads: `agent/testdata/` a
history, `server/testdata/` the whole system prompt, whose sections are
the templates in `server/prompts/`. `go test ./agent ./server -update`
rewrites them, and a diff there is a sign the pull request needs an
experiment.

Everything else needs only the tests: a bug fix that leaves the model's
view alone, the server, the sandbox, the deployment, refactors, docs. If
it makes a design decision, the pull request updates `ARCHITECTURE.md`
with it.

A pull request is the unit of change; an experiment is the evidence for
one. Most experiments come with one pull request, and the experiment's
folder goes in that pull request.

## Writing an experiment

[docs/experiments/README.md](docs/experiments/README.md) has the layout
and templates, and [docs/eval.md](docs/eval.md) how to run and read the
eval. In short:

1. Open the folder with the next number and a README with
   `Status: proposed`: why (with the runs or transcripts that show the
   problem), the change, the risks.
2. Run the scenarios the change touches before and after, on at least one
   Claude and one GPT model, at the capability tier's five trials. Run
   the whole regression tier after, on one cheap model.
3. Record both runs: the rows and reports in `results.md`, the records in
   `runs/`, and `-compare <before>,<after>`.
4. Read the failures in the transcripts and write down what they were. A
   number is not evidence until the failures behind it are understood.
5. Write the Decision and set the status. A rejected experiment is kept:
   the next person to try the same idea finds it.

If no scenario covers the behavior, add one first, with a reference
solution and a wrong one (`docs/eval.md`), and run it before the change:
that is the "before".

Without access to models, open the pull request with the README, the
Results section as `Not measured.` and the plan; a maintainer runs it.

## What does not go in den

- **Code for one model.** den has one harness for every model: no
  branch, fork, per-model setting or `if` on the model's name. A change
  that helps one family is made for all, and the eval shows it hurts
  none.
- **One product's behavior.** A product shapes its agent with its system
  prompt, its sources and its skills, through the turn API. den's eval
  fixtures are neutral for the same reason.

## Commits

One short line saying what changes, in English, with no body: the
pull request description and the experiment hold the rest.
