# Checklist

What den should have, as an open-source harness with ShopNexus as its first user. Checked means built.

## Loop

- [x] One call per turn, stateless runtime, workspace per conversation
- [x] Pause, stop, steer; deadline; loop check
- [ ] A tool call cut at the output limit comes back to the model as a failed call, not a failed turn
- [ ] A model stream that breaks midway is retried, not a failed turn
- [ ] Keepalive on the SSE stream through long reasoning
- [ ] Approval in two modes: a request the turn goes on past (ShopNexus), or a pause the turn resumes from once approved
- [ ] Hooks for the caller's guardrails: on input, tool results and the answer

## Context

- [x] Append-only history, for the prompt cache
- [x] Long output saved to a file, head and tail shown
- [ ] Compaction (a summary) when the context is nearly full, instead of ending the turn
- [ ] Images: in user messages and in tool results, released once seen
- [ ] Workspace per branch: a snapshot per turn, so the caller can fork a conversation

## Tools

- [x] Tool sources as commands; input and output checked by the broker
- [x] `[approval]` tools: the label, for an API that holds changes for a person (den holds none itself)
- [x] HTTP sources from an OpenAPI 3 document or a catalog; sources from a YAML file
- [ ] An MCP source
- [ ] Untrusted sources: descriptions and results marked as data
- [ ] Large catalogues: a capped list in the prompt, the rest behind `help`/search
- [x] Skills: Agent Skills by digest, mounted at `/skills`, listed in the prompt
- [ ] Skill dependencies: an environment per digest from the bundle's manifest

## Security

- [x] No secrets and no network in the sandbox; package proxy with a cooldown
- [ ] Secrets as placeholders, swapped by an egress proxy bound to a host (waits on a real key detector)

## Operations

- [ ] Per-call attribution (user, org, department) sent to the gateway
- [ ] Usage and cost per tool call

## Eval

- [x] Real-model scenarios with pass rates per model
- [ ] Run after every change to what the model reads (last run 2026-11-30: `tool_call_from_list` fails, see ARCHITECTURE.md)
- [ ] Checks that accept every correct wording
