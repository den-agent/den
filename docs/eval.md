# Evaluating den

den is measured with real models, because what it changes is what a model
reads: the harness section, tool results, error text. This page is how a
scenario is written, run and read. It applies to den's own suite in
`eval/` and to a product's suite (a product's agent on den, tested
against its own API), which is held to the same rules.

## Two suites

- **The harness suite** (`eval/` here) measures den: does a model read
  what den shows it the way den means it. Its fixtures are neutral (a
  shop API with fake data); nothing in it belongs to a product.
- **A product's suite** lives in the product's repository and runs turns
  through den's turn API (`POST /v1/turns`), with the product's real
  tools against a test deployment. It measures the product, and it is
  the held-out check for den: a harness change tuned on den's suite
  should not get worse there.

A harness change is evaluated as the harness and the model together, so
a comparison holds the model, the scenarios and the infrastructure fixed
and changes only the harness.

## Tiers

| Tier | Expected | Trials | When it runs |
|---|---|---|---|
| `regression` | passes every trial | 1 per model | every harness change, on one or two cheap models |
| `capability` | passes some of the time on some model | 5 per model | for an experiment, on every model it claims about |

An ablation arm (`ablation: true`) is a variant of the harness kept to
compare against, such as the edit scenarios with bash alone. It runs
only with `-ablation`.

The report says where results contradict a tier: a regression that
failed, a capability that every model passed in every trial (a
candidate to move to regression), and a scenario that never passed
(check the scenario before the harness). Moving a scenario is a hand
edit of its `tier`, made when it passed every trial on every model in
two runs in a row, misses that were the check's left out. One run of
five trials does not tell a model that never fails from one that fails
one time in ten.

A scenario that every model passes is not dropped for that: it is what
catches a harness change that breaks something, and a cheaper model may
still fail it. It moves to regression, where it costs one trial. It is
dropped when it tests something a unit test can test without a model,
or when another scenario covers it.

## A scenario

A scenario is a Go value in `eval/*_test.go`: the situation (prompt,
tools or sources, files, skills, an optional forced first call), the
check, and:

- `tier`, and `about`: one line on what it measures.
- `solve`: the reference solution, the replies of a model that does the
  task right (`sh(...)`, `edit(...)`, `use(...)`, `say(...)`).
- `wrong`: a plausible wrong solution, for any check that reads text.
- `hits`: text the model must have seen, so that a run that went
  another way does not count as a pass or a failure of this scenario.

`go test ./eval` (no `-models`) plays every reference and every wrong
solution through the real harness and sandbox. The reference must pass
and the wrong one must fail. A check that fails a right answer is found
there, not in a paid run.

Prefer scenarios that come from a failure seen in a real transcript.
Include the case where a behavior should happen and the case where it
should not (`failure_through_pipe` and `no_match_through_pipe`,
`skill_read_when_fits` and `skill_left_when_not`, `outcome_done` and
`outcome_queued`): a model that always does one thing then fails one of
the pair.

## Checks, from most to least trusted

1. **The state the turn left**: files, the calls an API received.
2. **A structured answer**, asked for in the prompt and parsed
   (`cancelled: yes|no|unknown`).
3. **Normalized text** in the answer (`says`, `avoids`): lowercased,
   typographic apostrophes folded. It fails right answers worded another
   way and passes wrong ones that contain the word; experiments 0008 and 0009
   had to replace such checks five times. Use it for a fact (a number,
   an id, a name), not for a judgment like "doubts" or "claims".
4. **The transcript**: a call made at most N times, a file printed once.
   Check the outcome and limits, not the path.
5. **An LLM judge**, only for what code cannot check, with an "unknown"
   answer, one judge per question, and its verdicts checked against a
   person's on a sample. den has none yet.

## Running

```sh
EVAL_BASE_URL=... EVAL_API_KEY=... go test ./eval -run TestEval -v -timeout 240m \
  -models claude-haiku-5-5,gpt-5.6-terra -out out/E-suite-r7
```

- `-tier regression|capability`, `-scenario <regexp>`, `-ablation`,
  `-runs N` (overrides the tier's trials), `-profile <file>` (model
  profiles over den's own, for an experiment on a profile).
- Each trial starts from a fresh workspace.
- `out/<run id>/` gets `results.jsonl` (one line per trial: pass, reason,
  calls, tokens, seconds), `report.txt`, and each trial's transcript. A
  recorded run commits its `results.jsonl`; the transcripts stay local.
- A trial the API or the harness did not finish is an infrastructure
  failure: reported, not counted.

The report gives, per model and tier, the passed trials with a 95%
Wilson interval, and how many scenarios passed in every trial (pass^k).
For a harness, passing every time matters more than passing on average.

## Comparing two runs

```sh
go test ./eval -run TestEval -v -compare out/E0009-r3,out/E0009-r4
```

Each side is a run's output directory or its committed records
(`../docs/experiments/suite/runs/E-suite-r8.jsonl`).

The comparison pairs the runs by cell (a scenario on a model), which
takes out the differences between scenarios and between models, and
lists the cells that moved. A sign test asks whether cells moved up more
often than down by chance. With five trials a cell, one more pass is
noise; a change is real when many cells move the same way, or one cell
moves from 0/5 to 5/5. Both runs must hold the models and the
infrastructure fixed.

## Reading transcripts

Read the failures of every run before believing its numbers. Most
surprises in den's history were the check, not the model: a phrase that
also appears in right answers, a count that left out a command, a check
that rewarded the conclusion the harness had told the model. Write down
what the failures were in the run's results (see `docs/experiments/README.md`).
