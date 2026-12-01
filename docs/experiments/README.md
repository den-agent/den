# Experiments and their runs

An experiment is one change meant to make models work better in den,
measured with real models before it is accepted. The change can be what
the model reads (the harness section, tool lines, messages, error text),
the tools it gets, or how the loop treats its calls. A change with nothing
to measure is a plain pull request, and the decision behind it, if any,
goes in the docs site's Design pages. [CONTRIBUTING.md](../../CONTRIBUTING.md) says
which pull requests need an experiment.

An experiment states a hypothesis and the runs that test it. It is not a
decision record: the Design pages say what den does and why, and cite
the experiment for the evidence.

## Layout

```
docs/
  runs.md                    the index of experiments and runs, generated
  experiments/
    0003-file-tools/
      README.md              the experiment: why, change, risks, results, decision
      results.md             every run that tested it, with its numbers
      runs/E0003-r4.jsonl    the eval's records of a run, one line per trial
    suite/                   runs of the whole suite that test no experiment
```

The status is a line in the README, not a folder, so links do not break
when an experiment is settled.

## Numbers live in one place

Every measured number (a pass rate, calls per trial, tokens) is written
once, in the `results.md` of the experiment the run tested, or in
`suite/results.md`. Everything else, the experiment's README and
the docs pages among them, cites the run id instead of copying the
number.

A run id is `E` + the experiment's four digits + `-rN` (`E0003-r1`), or
`E-suite-rN`; N counts up in time within the folder. An id never changes
once given. (Ids began with `D` while the folder was `docs/adr`; they
were renamed with it.)

`docs/runs.md` is generated from the `results.md` files and the README
headers: `go test ./docs -update` rewrites it, and `go test ./docs` fails
when an id is malformed, repeated, in the wrong folder, cited but never
recorded, or the index is stale.

## Recording a run

1. Run the eval with the run id as its output directory:
   `go test ./eval -run TestEval -v -models ... -scenario ... -out out/E0005-r2`
   (see [Running and comparing](https://den-agent.github.io/harness/eval/running/)). `eval/out/` is git-ignored: the
   transcripts stay on the machine that ran them.
2. Copy `eval/out/<id>/results.jsonl` to `runs/<id>.jsonl` in the
   experiment's folder. It is small, and it is what `-compare` reads, so a
   later run can be compared with this one on another machine. Runs before
   E-suite-r7 have none.
3. Add a row to the run table of `results.md`, and a section under it with
   the report the eval printed (`eval/out/<id>/report.txt`) and what the
   failures were, read from the transcripts. For a before and after, add
   the output of `-compare <before>,<after>`.
4. Update the README's Results and Decision, citing the id.
5. `go test ./docs -update`.

A run on changes that are not committed yet names the commit they are on
(`uncommitted, on c43bc1c`). Five trials per scenario and model show a
direction, not a significant difference; say so where it matters.

## README template

```md
# NNNN Title
Status: proposed | accepted | rejected | superseded by NNNN

## Why
The problem, with the run ids that show it.

## Change
What changes, in the code or in what the model reads.

## Risks
What could get worse, and what to watch for.

## Results
Runs: ENNNN-r1 to ENNNN-rN, in results.md. At most one sentence without
numbers on what was measured. `Not measured.` and the plan, until then.

## Decision
Required once accepted or rejected: what was decided and why, citing run
ids, and what is still uncertain.
```

## results.md template

```md
# NNNN Title: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| ENNNN-r1 | 2026-12-01 | one line, no numbers | commit | models, trials per scenario | -scenario filter | the headline numbers |

## ENNNN-r1

The report the eval printed, and what the failures were.
```

The first three header cells must be `Run`, `Date`, `What`.
