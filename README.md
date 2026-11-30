# den

An agent harness that gives the model a Linux box instead of a tool list.

The model gets three tools, `bash`, `write` and `edit`, in a sandbox that
lives for one turn and a workspace that lives for the conversation.
Everything else it can do is a command in that sandbox, so it composes calls
the way a person does, and only what it filters reaches its context:

```sh
shop listOrders status=open | jq '.items | length'
```

## The ideas

**A turn is one call.** The caller sends the whole history to
`POST /v1/turns`. den runs the loop, streams events over SSE, and keeps
nothing between turns but the workspace. The caller owns the state; a turn
can be paused, stopped or steered while it runs.

**Tools are commands.** A tool source becomes one command in the sandbox,
and its tools, defined in MCP's shape, become subcommands. A broker outside
the sandbox checks each input against the tool's schema, makes the call with
the source's credentials, and checks the result against the output schema.
A bad call reads exactly as a native tool call's would:

```
invalid input for listOrders: field "limit": got string, want integer
```

The system prompt lists every tool with its fields and the shape of its
result. A source is an HTTP API described by an OpenAPI document
(`tools.HTTP`, `tools.OpenAPISpec`), or anything that implements
`tools.Source`. The service reads its sources from a YAML file
(`SOURCES_FILE`):

```yaml
sources:
  - name: shop
    base: https://shop.example
    openapi: /openapi.json
    headers: {Authorization: "Bearer {token}"}   # the turn's token
```

Skills are [Agent Skills](https://agentskills.io/specification), as
published: a turn names them by digest, den mounts them read-only at
`/skills/<name>` and lists their descriptions, and the model `cat`s the
one a task needs.

**The sandbox holds nothing worth stealing.** No secrets and no network
(bubblewrap). Its only ways out are unix sockets: the broker, and a package
proxy that refuses versions younger than 7 days. A tool that changes
something can be marked `[approval]`: the call becomes a request a person
approves.

**Every byte the model reads is on purpose.**

- The history only grows, so the prompt cache keeps working. A full context
  ends the turn; nothing is trimmed or rewritten.
- Output over 4KB is saved to a file. The model reads its size, first and
  last lines, and searches the file instead of running the command again.
- Errors arrive as the tool wrote them, with secrets redacted.
- What den says itself lives in a few files (`runtime/harness.go`,
  `runtime/tools.go`, `messages.go`, `sandbox/messages.go`). `agent.Render`
  prints a request as the model reads it, and the eval runs real models
  against it.

## Use

```sh
curl -N -H "Authorization: Bearer $AGENT_KEY" http://agent:8080/v1/turns -d '{
  "conversation_id": "c-123",
  "instructions": "You are the support assistant.",
  "history": [{"role": "user", "content": "How many orders are still open?"}],
  "token": "<turn token, for the tool sources>"
}'
# event: tool_call ... event: tool_result ... event: step ... event: result
```

The root package also works alone: `agent.New(agent.Config{Model,
Instructions, Tools})` and `Run` give a stateless loop over any Go tools,
with no sandbox.

## Layout

```
agent.go, validate.go  the loop; input checked against JSON Schema
sandbox/               the bwrap sandbox: bash, write, edit
tools/                 Tool and Source (MCP's shape); HTTP APIs from OpenAPI or a catalog
skills/                Agent Skills (SKILL.md) by digest: fetched, checked, cached
runtime/               POST /v1/turns, SSE, the tool broker, the prompt sections
workspace/             workspaces in S3 as tar.zst, cached locally
cmd/agent/             the service; cmd/agent-tool/ is every source's command
eval/                  real-model scenarios
```

## Develop

```sh
go test -race ./...    # needs bwrap
EVAL_BASE_URL=... EVAL_API_KEY=... go test ./eval -v -models <model> -runs 3
```

The design and the reasons behind it, the settings and the deployment are
in [ARCHITECTURE.md](ARCHITECTURE.md).
