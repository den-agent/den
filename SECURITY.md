# Security

den runs code a model writes, so a way around its sandbox is the bug that
matters most. Please report one privately, not in a public issue.

## Report a vulnerability

Use GitHub's private reporting:
[Security, Report a vulnerability](https://github.com/den-agent/den/security/advisories/new).
Say what you ran, what you reached, and the version (the release tag or
the commit). A transcript or a turn request that shows it helps most.

In scope, for example:

- a command in the sandbox that reaches the host, the network, another
  conversation's workspace, or a credential of the runtime's;
- a turn's secret value shown to the model, in an event, or in the
  stored history;
- egress that reaches a host the turn did not allow, or a private
  address;
- a skill, plugin or attachment fetched from outside its allowed origins.

Out of scope: what the caller's own tools do with a call, and an image a
deployment builds on top of den's. The design, and what den does not
guard against, is on the
[security page](https://den-agent.github.io/den/design/security/).

## Versions

Before 1.0, fixes go to the latest release only.

den has one maintainer: reports are answered as soon as possible, with no
fixed time.
