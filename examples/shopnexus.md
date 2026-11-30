# Example: ShopNexus

ShopNexus, a marketplace, runs den as the assistant of its staff console.
This page shows the code on both sides, taken from that deployment and cut
down to what matters. It is one way to use den, not the only one.

The two sides meet in three places only:

| Where | What |
|---|---|
| `POST /v1/turns` and its SSE stream | the server sends a turn and stores what comes back |
| a sources file | den learns which API is a tool source, and how to call it |
| a catalog endpoint | the server says, per turn, which tools this agent may use |

Who does what:

- **den** runs the loop and the sandbox. Its broker checks each tool call's
  input and output and adds the turn's token. It writes the `<tools>` and
  `<skills>` sections and keeps the workspace.
- **The server** decides which tools a turn gets (the agent's
  capabilities and the staff member's role). It also stores the history,
  holds changes for approval and draws the UI.

## 1. The tool source

`infra/stack/agent/sources.yaml`, which the service reads from
`SOURCES_FILE`:

```yaml
sources:
  - name: shopnexus                         # the command in the sandbox
    base: ${SERVER_URL}                     # from the environment
    catalog: /v1/console/agent/operations   # the server picks the tools per turn
    timeout: 2m
    headers:
      Authorization: Bearer {token}         # the turn's token, added by the broker
      X-Requested-With: shopnexus-console   # the console API's CSRF header
      X-Agent-Conversation: "{conversation_id}"
```

The token never enters the sandbox: the command talks to the broker over a
unix socket, and the broker adds the header.

An API that offers the same tools to everyone would use `openapi:
/openapi.json` instead of `catalog`, and den would read the OpenAPI
document itself.

## 2. Which operations an agent may use

The server marks them in its OpenAPI spec:

```yaml
supportTickets:
  get:
    operationId: listConsoleTickets
    x-capability: tickets.read      # an agent with this capability gets the tool
    summary: The ticket queue, newest first.
```

At startup it reads the spec into a catalog. Each operation's schemas are
inlined, and every change waits for approval:

```go
o := Operation{
    Name:     strings.Replace(op.OperationID, "Console", "", 1), // listConsoleTickets → listTickets
    Method:   method,
    Path:     path,
    Summary:  op.Summary,
    Approval: method != http.MethodGet,
}
// path and query parameters, and the JSON body, with every $ref resolved;
// Output is the schema of the first 2xx application/json response
```

`GET /v1/console/agent/operations`, called with the turn's token, returns
the operations that this agent's capabilities and this staff member's role
allow, in den's catalog format (`source.Catalog`):

```json
{"operations": [
  {"name": "listTickets", "method": "GET", "path": "/v1/console/tickets",
   "summary": "The ticket queue, newest first.", "approval": false,
   "parameters": [{"name": "status", "in": "query", "required": true,
                   "schema": {"type": "string", "enum": ["open", "resolved"]}}],
   "output": {"type": "object", "required": ["items"], "properties": {"items": {"type": "array"}}}},
  {"name": "replyTicket", "method": "POST", "path": "/v1/console/tickets/{id}/replies",
   "summary": "Reply in a ticket's chat as ShopNexus.", "approval": true,
   "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}],
   "body": {"type": "object", "required": ["body"], "properties": {"body": {"type": "string"}}}}
]}
```

## 3. Sending a turn

The server keeps the history and sends all of it on every turn; den keeps
nothing between turns but the workspace.

```go
body, _ := json.Marshal(runtimeTurn{
    ConversationID: conversation.ID.String(),
    TurnID:         turn.ID.String(),
    Instructions:   instructionsOf(agent), // the agent's instructions + the console's conventions
    History:        history,               // every stored message
    Token:          token,                 // a turn token, expires at the deadline
    Model:          route.model,           // model and gateway key per turn,
    ModelKey:       route.key,             // so each caller's budget applies
    Deadline:       turn.DeadlineAt,
})
req, _ := http.NewRequestWithContext(ctx, http.MethodPost, runtimeURL+"/v1/turns", bytes.NewReader(body))
req.Header.Set("Authorization", "Bearer "+runtimeKey)
// 409: a turn is already running in this conversation.
// 200: an SSE stream follows.
```

What the server adds to the system prompt about its tools, beyond den's
mechanics:

```go
const shopnexusText = "<shopnexus>\n" +
    "The shopnexus tools call the ShopNexus API as the staff member you work for, with their rights. " +
    "A change waits for a staff member, who approves or rejects it in the console. " +
    "shopnexus listAgentApprovals shows what became of this conversation's requests; " +
    "decisions made since you last worked also come in the context of the next user message.\n" +
    "</shopnexus>"
```

Each user message carries a `context` (the time, the staff member, the
record the conversation is about), which the model reads in a `<context>`
block in front of the message. The server stores it with the message, so
later turns read it the same way and the prompt cache holds.

## 4. Reading the stream

```go
switch e.Type {
case "text", "reasoning":
    // batched into text.delta / reasoning.delta for the console
case "tool_call":
    emit("tool.started", ...)
case "tool_result":
    emit("tool.finished", ...)
case "step":
    store.AppendMessages(turn.ID, e.Messages) // each finished step is stored at once
}
// The last event, "result", has the usage, the stop reason
// (done, stopped, context_full, ...) and any error.
```

A running turn is controlled with `POST /v1/turns/{conversation_id}/pause`,
`/stop` or `/steer`, each with `{"turn_id": "..."}`.

## 5. What the model sees and does

den lists the catalog in the system prompt:

```
shopnexus
- listTickets status kind? limit? → {items[], total?}: The ticket queue, newest first.
- replyTicket [approval] id body → {approval_id, status}: Reply in a ticket's chat as ShopNexus.
```

and the model calls the tools as commands, filtering what it reads:

```sh
shopnexus listTickets status=open kind=carrier | jq '.total'
shopnexus replyTicket id=T-104 body='We are checking with the carrier.'
# {"approval_id":"0193e0c4-...","status":"pending"}
```

A bad call reads as a native tool call's would, on stderr with exit code 1:

```
invalid input for listTickets: field "limit": maximum: got 100, want 50
```

A call the API refuses reads as what its status means, then the body:

```
conflict: {"code":"ORDER_STATE","message":"order is in state shipped"}
```

An empty answer reads `ok`, and a 202 `accepted, not finished yet`, so a
queued change is not reported as done.

## 6. Holding changes for approval

den only labels a tool `[approval]`; holding the change is the API's job.
The server's gate sits in front of the console API:

```go
op, ok := svc.Operation(r.Method, route(r.Method, r.URL.Path))
if !ok || !domain.Grants(turn.Capabilities, turn.Role, op) {
    httpx.WriteError(w, r, log, domain.ErrOperationForbidden) // the model reads this error
    return
}
r.Header.Del("Authorization")
if op.Approval { // POST, PUT, PATCH, DELETE
    turn.Hold = func(w http.ResponseWriter, r *http.Request) {
        hold(w, r, turn, op, approval) // stores the request; answers 202 {approval_id, status: "pending"}
    }
}
```

When a staff member approves it in the console, the server replays the
stored request as that staff member.

## Design notes

### The ShopNexus API from the sandbox

Decided 2026-11-27. The model reads and changes ShopNexus data through the
server's REST API, not tools written for the agent: the console's
endpoints, their checks and their audit serve the agent too, and the MCP
server goes.

- **The `shopnexus` tools** are the operations this turn may call, which
  the broker lists from the server when the turn starts
  (`GET /v1/console/agent/operations`, with each operation's answer
  schema) and calls as REST (`source.HTTP` with a `source.Catalog`). The
  source is configured in the umbrella's `infra/stack/agent/sources.yaml`
  (`SOURCES_FILE`); den has no code of its own for it. The model runs them as
  `shopnexus <op> name=value ...` or with one JSON object ("Tool sources
  and secrets"). Nothing needs a new build when the API changes.
- **Capabilities.** Each console operation in the server's OpenAPI names
  one, `x-capability` (`tickets.read`, `accounts.suspend`, ...), or `none`
  for what an agent never calls (sign-in, members, settings, the agent's
  own endpoints). An agent (the console's agent settings) holds a set of
  capabilities; a turn may call an operation when its agent holds the
  capability and the staff member's role allows the route. Parameters are
  not looked at; the handler's own checks (a record the member may not see
  is 404) still apply.
- **The turn token** is minted per turn, stored hashed with the turn, and
  valid while the turn runs and until its deadline. The broker adds it; the
  sandbox never sees it.
- **Every change waits for approval.** An operation that is not a GET has a
  side effect: called with a turn token it does not run but becomes an
  approval request (202, with its id), which a staff member approves or
  rejects in the console. Approving runs the stored request as that staff
  member, through the same handler. The CLI marks these operations
  `[approval]`, and the harness tells the model to gather first and ask for
  the changes together near the end. It is a leaning, not a rule.
- **Calls are recorded**: every call with a turn token, with the turn, the
  operation and the ids in its path.

### Server-side work

- `x-capability` on every console operation, and a test that none lacks it.
- The turn token and its middleware on the console routes; approvals and
  their console endpoints; `GET /v1/console/agent/operations`.
- The turn caller: calls `POST /v1/turns`, stores each `step` event's
  messages (the conversation's history is those messages, in order), turns
  the events into the console's live events, and drives pause, stop, steer
  and resume through the runtime. One conversation runs one turn at a time;
  the runtime's lock is per process.
- List filters on the REST API where the MCP tools had one-off reads
  (orders, listings and tickets of an account), and removing the MCP
  server, the old run protocol, steps, sources, documents, ask_user,
  blocks and skills. They come back later, built on this.

### In the umbrella repository

In the umbrella, following its rule that compose and the cluster stay in
step:

- **Shared settings**: `infra/stack/env/agent.env` (compose's
  `env_file`, the chart's `.Files.Get`) and
  `infra/stack/package-proxy/config.yaml`. Garage answers as
  `garage:3900` in both, so `S3_ENDPOINT` is in `agent.env`. The server's
  address and the keys differ, so they are in compose's `x-agent-env-*`
  blocks and in `templates/agent.yaml`.
- **compose**: `agent-*`, `package-proxy-*` and
  `objectstore-init-agent-*` in each stack, the runtime with
  `security_opt: [seccomp=./infra/stack/seccomp/agent.json,
  systempaths=unconfined]`.
- **chart**: `templates/agent.yaml` (one pod, `Recreate`, the
  `Localhost` profile with `procMount: Unmasked` and `hostUsers: false`,
  `WORKSPACE_CACHE` an `emptyDir`), `templates/package-proxy.yaml`, the job
  `objectstore-init-agent-workspaces`, NetworkPolicies `to-agent`
  and `to-package-proxy`, and the Secret `agent-secrets`
  (`cmd/seal`). All of it is off until `agent.enabled`.
