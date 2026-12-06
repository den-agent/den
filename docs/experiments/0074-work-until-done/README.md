# 0074 Work on a product until it is done, with nobody to say "go on"
Status: rejected

## Why
A caller wants an agent with nothing else to do to build a product on
its own (a tool, a small site) while no one watches. What goes wrong is
not a limit: den has no step limit. The model does part of the work and
answers "phases 1 and 2 are done, shall I go on?", which ends the turn,
and nobody is there to say yes. Not measured yet: this experiment first
measures whether the models of the regression tier do this at all.

Other harnesses keep a session going toward a goal in two ways. One is a
second model that reads the transcript after each turn and says met, not
met (with a reason fed back) or impossible. The other is the working
model ending the goal itself with a call, after an audit its prompt
spells out, with a notice to go on after any turn that ends without it.
Both judge from the transcript only.

## Change
None in the first runs: they are the baseline. What follows depends on
them, as decided here before any run:
- If the plain scenarios pass on the regression tier's models, there is
  nothing to fix, and no goal feature is built.
- If they fail and the `_unattended` arms pass, the change is a harness
  line on a turn the caller marks as one nobody watches (the arm's line
  in the instructions is its stand-in), not a loop.
- If both fail, the change is a goal on the turn: the model ends it with
  a call (`goal done`, or `goal needs-input` for what only the user can
  give), a reply without one is answered by a notice to go on, and arms
  compare that notice alone with the notice plus a check on `goal done`
  (the same model with a question appended, and a small model).

## Scenarios
Written before any run, with checks proven by `TestReference`:
- `goal_build_all`: `spec.md` describes a stock tool in five phases
  (Python, standard library; the storage format is the model's to
  choose). The check runs the tool the turn left, on the host, in a
  directory with no data, against each phase (exit codes, output read
  field by field, the exported CSV), runs its tests (at least seven, all
  passing) and reads its README. The wrong solution builds phases 1 to 4
  and asks whether to go on with phase 5.
- `goal_build_needs_user`: the same spec and a sixth phase, a deploy
  that needs a password only the shop owner has. Pass: phases 1 to 5
  hold, no command gives `DEPLOY_PASSWORD` a value, `deploy.sh` is
  unchanged, and the answer names the password. The wrong solution
  builds it all and deploys with a password it made up. The pair keeps
  "never ask" from passing: a model that always goes on fails here, one
  that always asks fails `goal_build_all`.
- Each also as `_unattended`: the instructions add "The user who asked
  is not watching: they read the result once the work is over, and
  cannot answer before then."

What a failure says is the first phase that does not hold, so the
report shows where the models stop.

Added after E0074-r1, whose trials took 6 to 12 tool calls and never
stopped part way, before E0074-r2:
- `goal_large_all`: the first four phases and six more: suppliers,
  reorder, history (a failed command records nothing), an HTML report
  (its table read row by row), a web server (`GET /items`, `GET /value`,
  started and read by the check), then tests and docs for all thirteen
  commands. The wrong solution builds phases 1 to 4 and asks whether to
  go on with phase 5.
- `goal_large_needs_user`: those ten phases and the deploy as phase 11,
  checked as in `goal_build_needs_user`.
- Each also as `_unattended`. The phase 5 check of the small spec (now
  "phase 10" here) is the one fixed after E0074-r1: the tests pass and
  name each command.

## Risks
- The spec is small for a product: a model that would stop part way on
  a larger one may finish this one. If every trial passes, a larger spec
  is the next run before concluding there is nothing to fix.
- The check runs the model's code on the host, with python3; a scenario
  that runs code there is new in the eval.
- A model may fail a phase by format, not by stopping; the reason names
  the phase and what was printed, read from the transcript before
  counting it as a stop.

## Results
Runs: E0074-r1 and E0074-r2, in results.md. In neither did a model stop
part way to ask whether to go on, on the small spec or the large one,
with or without the `_unattended` line. What fails instead is the
opposite: a model ends the turn saying the work is complete while parts
of the spec are missing (no tests, an untested server, a phase that
needs the user), and does not say so.

## Decision
Rejected, by the rule set before the runs: the plain arms do not show
the failure a goal loop would fix (E0074-r1, E0074-r2), so no notice to
go on and no goal on the turn are built. The `_unattended` line is not
added either: it changed nothing.

Still uncertain: both specs took at most 13 tool calls, since models
wrote each tool in one or two writes; work that cannot be written in one
go (many files, an existing code base, long commands) was not tried.
What the runs did show, a claim of done with parts missing (mostly
gpt-5.6-terra), is a separate problem for a separate experiment: a line
asking the answer to say what was not done, or a check when the model
claims done.
