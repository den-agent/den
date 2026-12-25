# Changelog

Before 1.0, a minor version (0.x.0) may break the API; a patch never does.

## Unreleased

Breaks: `OUTPUT_INLINE_BYTES` is required.

- `OUTPUT_INLINE_BYTES` has no default any more: den does not start without
  it, and `server.New` and `sandbox.Start` refuse a configuration with no
  `MaxInline`. It is a cap against a runaway output only, so the operator
  chooses it rather than running on a number nobody set.
- The eval takes `-inline-bytes`, required with `-models`.
- A pipe whose reader stopped early, as `| head` does, is no longer a
  failure: it ended with exit code 141 under `pipefail` and sent the model
  back to read again. A real failure in any stage still shows.
- `pack-skills <skills-dir> <out-dir>`, in the image, packs a directory of
  skills into bundles and a manifest, for a caller not written in Go.
- `seccomp.json` is the seccomp profile den's container needs.

## 0.2.5 (2026-12-10)

Images: `ghcr.io/den-agent/den:0.2.5` and `ghcr.io/den-agent/den:0.2.5-office`.
Nothing breaks.

- `client.Awaiting(output)` is the error for a call a person will decide
  on later, as `client.Declined` is for one they said no to: the call's
  result is `awaiting`, with the output. An `mcpsource.Gate` can now
  leave a call for a later decision.
- `Source.Run` runs a tool's handler outside a turn, for a call a person
  approved later; for an MCP source, the server's call with den's result.
  The source's gate runs again, so it must let the approved call through.
- `mcpsource.Background(names...)` marks an MCP server's slow tools
  background: a call returns at once and its result comes after the answer.
- A command's output is shown whole up to 16KB (was 4KB), settable with
  `OUTPUT_INLINE_BYTES`.
- A tool's line in the prompt shows the fields of its result's nested
  objects, while the list stays within 16KB.

## 0.2.4 (2026-12-09)

Images: `ghcr.io/den-agent/den:0.2.4` and `ghcr.io/den-agent/den:0.2.4-office`.
Nothing breaks.

- A host the caller allowed stops holding once the turn holds a secret it
  did not hold then, such as a value a guard's answer hides: the next
  connection to the host asks the caller again, with the secrets as they
  stand. An answer given while the turn held those secrets still holds.

## 0.2.3 (2026-12-09)

Images: `ghcr.io/den-agent/den:0.2.3` and `ghcr.io/den-agent/den:0.2.3-office`.
Nothing breaks: a result without `secrets` reads as before.

- A call's result may name values to hide (`secrets` on `call_result`,
  `client.Result.Secrets`): the command gets the result as it is, the
  model reads each value as `[hidden: NAME]`, and the turn's commands
  have it as `$NAME` from their next command, under the rules and the
  limit of a turn's secrets. A list den cannot use fails the call.
- A value a subagent's guard check hides reaches the turn's own sandbox
  before its next command, not while a command may still run there.

## 0.2.2 (2026-12-09)

Images: `ghcr.io/den-agent/den:0.2.2` and `ghcr.io/den-agent/den:0.2.2-office`.
Nothing breaks.

- A turn's deadline defaults to at most 60 minutes (`TURN_MAX_DEADLINE`),
  up from 30.
- The system prompt says a caller's sources are bash commands, not tools
  of their own (experiment 0097).

- An office variant of the image, `ghcr.io/den-agent/den:X.Y.Z-office`
  (and `:main-office`): the base plus LibreOffice without the GUI,
  openpyxl, python-docx, python-pptx, matplotlib, pandas and the Noto
  fonts, so the model makes Excel, Word, PowerPoint and PDF files and
  charts. The default build target stays the base.
- The sandbox sees `/etc/fonts`, `/etc/libreoffice`, `/etc/matplotlibrc`,
  `/var/cache/fontconfig` and `/var/lib/libreoffice` when the image has
  them, which fontconfig, LibreOffice and matplotlib need. The office
  image builds the font cache and keeps LibreOffice's profile in `/tmp`,
  out of the saved workspace.

## 0.2.1 (2026-12-09)

Image: `ghcr.io/den-agent/den:0.2.1`. 0.2.0 has the same code but no
image: its build failed the lint. Nothing breaks: a turn without `guard`
runs as on 0.1.0.

- A turn's `guard` asks the caller to check each command's output, and
  each finished job's notice, before the model reads it (`guard check`):
  the caller lets it through, masks it, flags it, withholds it, or hides
  values in it as secrets of the turn. `client.Guard` answers it.
- A call names the tool call whose bash command made it (`tool_call_id`).

## 0.1.0 (2026-12-08)

First release. Image: `ghcr.io/den-agent/den:0.1.0`. What is built: the
[status page](https://den-agent.github.io/den/start/status/).
