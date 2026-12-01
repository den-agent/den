# Checklist

What den should have, as an open-source harness. Checked means built.

## Loop

- [x] One call per turn, stateless runtime, workspace per conversation
- [x] Pause, stop, steer; deadline; loop check
- [x] A tool call cut at the output limit comes back to the model as a failed call, not a failed turn
- [x] Keepalive on the SSE stream through long reasoning
- [ ] Approval in two modes: a request the turn goes on past, or a pause the turn resumes from once approved
- [ ] Hooks for the caller's guardrails: on input, tool results and the answer

## Context

- [x] Append-only history, for the prompt cache
- [x] Long output saved to a file, head and tail shown
- [ ] Compaction (a summary) when the context is nearly full, instead of ending the turn
- [ ] Memory: what an agent keeps across conversations
- [ ] Images: in user messages and in tool results, released once seen
- [ ] Workspace per branch: a snapshot per turn, so the caller can fork a conversation

## Tools

- [x] Tool sources as commands; input and output checked by the broker
- [x] The caller's tools sent with the turn and run by the caller; a Go client that registers each tool with its handler
- [x] `[approval]` tools: the label, for a caller that holds changes for a person (den holds none itself)
- [ ] Untrusted sources: descriptions and results marked as data
- [ ] Large catalogues: a capped list in the prompt, the rest behind `help`/search
- [x] Skills: Agent Skills by digest, mounted at `/skills`, listed in the prompt
- [ ] Skill dependencies: an environment per digest from the bundle's manifest

## Security

- [x] No secrets and no network in the sandbox; package proxy with a cooldown
- [ ] Secrets as placeholders, swapped by an egress proxy bound to a host (waits on a real key detector)
- [x] A command's saved output capped at 64MB; what a background process prints after its command ends is dropped
- [ ] A disk quota for the workspace and /tmp during a turn (the size limit is checked only when the workspace is saved)
## Operations

- [ ] Per-call attribution (user, org, department) sent to the gateway
- [ ] Usage and cost per tool call

## Eval

- [x] Real-model scenarios with pass rates per model
- [x] Runs recorded with an id, numbers in one place ([runs.md](runs.md))
- [x] Regression and capability tiers; every scenario's reference and wrong solution played in CI ([eval.md](eval.md))
- [x] A run's records committed, and two runs compared cell by cell
- [ ] Run after every change to what the model reads (a rule in CONTRIBUTING.md, not enforced)
- [ ] Checks that accept every correct wording

## How it was tested

The checked items were tested with `go test -race ./...`, the eval, the image end to end
with an S3 store and a real model, and the compose dev stack: a turn through
Bifrost that installed an npm package through package-proxy, then a
second turn on a recreated container; and the dev cluster: a turn that
installed npm and PyPI packages through package-proxy. By part:

- the loop with the `Stop` values above, the loop check, redaction, and
  saving long output; `ToolError`, the step limit, the final-step note, the
  omission of old results and the refusal of large results are gone
- `Message.Context`, the append-only view and its golden file
- the sandbox: bash with state between calls, write, edit, timeouts,
  background processes, loopback forwards, close, cgroup limits
- the workspace store against Garage (2026-11-28): local cache by ETag,
  download on another pod, expiry, size cap, safe pack and unpack
- tool sources (2026-11-30, run by the caller 2026-12-01): `agent-tool`
  under each source's name, the broker (input and output checked, each
  call handed to the caller as a `call` event and answered by a POST, a
  timeout the model reads), the client (tools from Go types, calls run
  concurrently, panics and errors returned to the model), the `<tools>`
  section
- skills (2026-11-30, uploads and URLs 2026-12-01): the store (bundles
  fetched from the turn's URL at an allowed origin with no redirects, or
  uploaded by the caller to `/invocations`, hash and
  `SKILL.md` checked, kept per digest, pruned, and capped in total with
  the least recently used removed and skills in use spared, size and
  unpacking capped), a turn naming one the runtime lacks and could not fetch refused
  as `missing_skills` with why, and the client's upload and retry, a
  skill whose `SKILL.md` names another left out and reported, the frontmatter checks, the mount at `/skills`, the
  `<skills>` catalog of `metadata.when` lines, refused past its cap,
  `den-requires`, stable bundle digests; the eval scenarios
  `skill_read_when_fits`, `skill_left_when_not`, `skill_among_many`,
  `skill_reference_on_demand`, `skill_instructions_win`,
  `skill_choice_asked` and `skill_choice_given`
- the runtime: the API (AgentCore's HTTP contract: `/invocations` with
  200 refusals and codes, `/ping` busy while a turn runs, the session
  header from the client; 2026-12-01), SSE, the lock, slots, the deadline,
  the workspace and sandbox started alongside the first model call
  (2026-12-01), egress to the package proxy
  (npm, PyPI and Go installs tested), the model and key per turn, the
  harness section
- the compose services, the chart templates (helm unittest), the
  workspaces bucket job
- the eval: the schema and error scenarios through the loop, and three
  sandbox scenarios through the runtime (saved output searched, a failure
  seen through a pipe, a background server), the edit scenarios in two
  arms. Decisions measured with it and every run's numbers:
  [runs.md](runs.md); the latest check of the whole suite is the
  last `D-suite` run there
