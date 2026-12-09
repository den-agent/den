# Changelog

Before 1.0, a minor version (0.x.0) may break the API; a patch never does.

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
