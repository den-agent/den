# Changelog

Before 1.0, a minor version (0.x.0) may break the API; a patch never does.

## Unreleased

- A turn's `guard` asks the caller to check each command's output, and
  each finished job's notice, before the model reads it (`guard check`):
  the caller lets it through, masks it, withholds it, or hides values in
  it as secrets of the turn. `client.Guard` answers it.

## 0.1.0 (2026-12-08)

First release. Image: `ghcr.io/den-agent/den:0.1.0`. What is built: the
[status page](https://den-agent.github.io/den/start/status/).
