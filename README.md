# den

den runs an LLM agent in a Linux sandbox. The model works with a shell
and a workspace, and your APIs show up as commands it can pipe.

```sh
$ shop listOrders status=open | jq '.items | length'
42
```

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/public/den-overview-dark.png">
  <img alt="One turn: your server sends it to den; the agent loop calls the LLM and runs bash in a sandbox with no network; a tool call goes through the broker back to your server; the workspace is saved to S3." src="docs/public/den-overview-light.png">
</picture>

## Why

Most agent frameworks give the model a list of tools and paste each result
into the context. One large API response, and the context fills with JSON
the model never needed.

A shell avoids most of that. The model can cut a response down with `jq`
before reading it, save long output to a file and search it, and chain
calls with pipes. Models have seen a lot of shell, so they are already
good at this.

den gives the model that shell and keeps it contained:

- The sandbox (bubblewrap) has no network and holds no secrets. Tool calls
  leave through a broker outside it, which checks them against their
  schema and hands them to your server, which runs them with its own
  rights. den never holds a credential of yours.
- A tool is a schema and a handler, registered in one place in your code.
- Skills use the [Agent Skills](https://agentskills.io) format, so
  published skills work as they are.
- The history only grows, so the provider's prompt cache keeps working
  from turn to turn.

## How it works

den is a Go service. You send it a conversation, it runs the turn and
streams back what happened. It keeps no state between turns except each
conversation's files, which it saves to S3.

```sh
curl -N http://localhost:8080/invocations \
  -H "Content-Type: application/json" \
  -d '{"turn": {
    "conversation_id": "c-1",
    "instructions": "You help the support team.",
    "history": [{"role": "user", "content": "How many orders are still open?"}]
  }}'
```

The API is the HTTP contract of Amazon Bedrock AgentCore Runtime
(`POST /invocations`, `GET /ping` on port 8080), so the same image runs
in a cluster or as an AgentCore runtime.

A turn can carry tools. With the Go client, each tool is registered with
its handler, and your server runs every call the model makes:

```go
shop := client.NewSource("shop",
	client.NewTool("listOrders", "List orders, newest first.",
		func(ctx context.Context, in ListOrdersIn) (OrderPage, error) {
			return orders.List(ctx, userOf(client.CallOf(ctx)), in)
		}),
)
stream, err := c.Start(ctx, api.TurnRequest{ConversationID: "c-1", Instructions: "...", History: history}, shop)
for e := range stream.Events() {
	// store the messages of each finished step
}
```

## Docs

**[den-agent.github.io/den](https://den-agent.github.io/den/)**:
the [quickstart](https://den-agent.github.io/den/start/quickstart/),
the [design](https://den-agent.github.io/den/design/) with every flow
drawn, the [API](https://den-agent.github.io/den/api/),
[deploying](https://den-agent.github.io/den/operations/) and
[how den is measured](https://den-agent.github.io/den/eval/). The
site's source is [docs/](docs/).

## Status

Early. It runs on Linux only, since the sandbox is bubblewrap. The
[status page](https://den-agent.github.io/den/start/status/) has what
is built. Releases are tagged; before 1.0 a minor version may break the
API ([CHANGELOG.md](CHANGELOG.md)). To report a security problem, see
[SECURITY.md](SECURITY.md).

To work on den: `go test -race ./...` (needs bwrap). Pull requests that
change what the model sees need an experiment: see
[CONTRIBUTING.md](CONTRIBUTING.md).

## License

Apache 2.0, see [LICENSE](LICENSE).
