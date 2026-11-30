# den

den runs an LLM agent in a Linux sandbox. The model works with a shell
and a workspace, and your APIs show up as commands it can pipe.

```sh
$ shop listOrders status=open | jq '.items | length'
42
```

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
  schema and adds the credentials.
- An HTTP API becomes a command, from its OpenAPI document.
- Skills use the [Agent Skills](https://agentskills.io) format, so
  published skills work as they are.
- The history only grows, so the provider's prompt cache keeps working
  from turn to turn.

## How it works

den is a Go service. You send it a conversation, it runs the turn and
streams back what happened. It keeps no state between turns except each
conversation's files, which it saves to S3.

```sh
curl -N http://localhost:8080/v1/turns \
  -H "Authorization: Bearer $AGENT_KEY" \
  -d '{
    "conversation_id": "c-1",
    "instructions": "You help the support team.",
    "history": [{"role": "user", "content": "How many orders are still open?"}]
  }'
```

Tool sources are listed in a YAML file:

```yaml
sources:
  - name: shop
    base: https://shop.example
    openapi: /openapi.json
    headers:
      Authorization: Bearer {token}   # the token the turn was sent with
```

## Status

Early. [ShopNexus](examples/shopnexus.md) runs den for its staff console,
in its dev environment for now. It runs on Linux only, since the sandbox
is bubblewrap. Context compaction and MCP sources are not built yet; the
[checklist](docs/checklist.md) has the rest.

## Docs

- [ARCHITECTURE.md](ARCHITECTURE.md): the design and the reasons for it
- [docs/deploy.md](docs/deploy.md): the image, its settings, and running it
  in a container or in Kubernetes
- [examples/shopnexus.md](examples/shopnexus.md): a real deployment, with
  the code on both sides
- [docs/runs.md](docs/runs.md): the changes measured with the eval, and
  every run
- [docs/eval.md](docs/eval.md): how den is measured with real models

To work on den: `go test -race ./...` (needs bwrap). Pull requests that
change what the model sees need an experiment: see
[CONTRIBUTING.md](CONTRIBUTING.md).

## License

Apache 2.0, see [LICENSE](LICENSE).
