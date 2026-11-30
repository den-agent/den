# Decisions and their measurements

An ADR records one change made to improve how well models work in den:
what the model reads (the harness section, tool lines, messages), the tools
it gets, how the loop treats its calls. Each one is measured with the eval
(`eval/`) before it is accepted. Design decisions with nothing to measure go
in `ARCHITECTURE.md`.

## Layout

```
docs/
  runs.md                    the index of ADRs and runs, generated
  adr/
    0003-file-tools/
      README.md              the ADR
      results.md             every run that tested it, with its numbers
    suite/results.md         runs that test no ADR (a check of the whole suite)
```

The status is a line in the README, not a folder, so links do not break
when an ADR is settled.

## Numbers live in one place

Every measured number (a pass rate, calls per run, tokens) is written once,
in the `results.md` of the ADR the run tested, or in `suite/results.md`.
Everything else, the ADR's own README and `ARCHITECTURE.md` among them,
cites the run id instead of copying the number.

A run id is `D` + the ADR's four digits + `-rN` (`D0003-r1`), or
`D-suite-rN`; N counts up in time within the folder. An id never changes
once given.

`docs/runs.md` is generated from the `results.md` files and the ADR
headers: `go test ./docs -update` rewrites it, and `go test ./docs` fails
when an id is malformed, repeated, in the wrong folder, or the index is
stale.

## Recording a run

1. Run the eval with the run id as its output directory:
   `go test ./eval -run TestEval -v -models ... -scenario ... -out out/D0005-r2`
   (see [../eval.md](../eval.md)). `eval/out/` is git-ignored; the
   transcripts and `results.jsonl` stay on the machine that ran them.
2. Add a row to the run table of the ADR's `results.md`, and a section
   under it with the report the eval printed (`eval/out/<id>/report.txt`)
   and what the failures were. For a before and after, add the output of
   `-compare out/<before>,out/<after>`.
3. Update the ADR's Results and Decision, citing the id.
4. `go test ./docs -update`.

A run on changes that are not committed yet names the commit they are on
(`uncommitted, on c43bc1c`). Three runs per scenario and model show a
direction, not a significant difference; say so where it matters.

## ADR template

```md
# NNNN Title
Status: proposed | accepted | rejected

## Why
The problem, with the run ids that show it.

## Change
What changes, in the code or in what the model reads.

## Risks
What could get worse, and what to watch for.

## Results
Runs: DNNNN-r1 to DNNNN-rN, in results.md. At most one sentence without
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
| DNNNN-r1 | 2026-12-01 | one line, no numbers | commit | models, runs per scenario | -scenario filter | the headline numbers |

## DNNNN-r1

The report the eval printed, and any analysis.
```

The first three header cells must be `Run`, `Date`, `What`.
