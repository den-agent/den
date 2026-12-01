# Example: ShopNexus

ShopNexus, a marketplace, runs den as the assistant of its staff console.
This page shows the code on both sides, taken from that deployment and cut
down to what matters. It is one way to use den, not the only one.

The two sides meet in one place: den's HTTP API, which the server calls
with den's Go client (`client`).

| Where | What |
|---|---|
| `POST /invocations` with a turn, and its SSE stream | the server sends a turn, with the tools it may use, and stores what comes back |
| `call` events and `POST /invocations` with a call result | den hands each tool call to the server, which runs it and sends the result |

Who does what:

- **den** runs the loop and the sandbox. Its broker checks each tool call's
  input and output, hands the call to the server and waits for its result.
  It writes the `<tools>` and `<skills>` sections and keeps the workspace.
- **The server** decides which tools a turn gets (the agent's
  capabilities and the staff member's role) and runs every call. It also
  stores the history, holds changes for approval and draws the UI.

den never calls the server, and has no credentials for it.

## 1. Which operations an agent may use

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

## 2. The operations as tools

Per turn, the server turns the operations the turn may use into one
source, `shopnexus`. A tool's input is one object, its path and query
parameters first, then the body's fields. Its handler makes the
operation's request through the server's own root handler, in process,
with the turn's token:

```go
func (h *Handler) Tools(ops []domain.Operation, token string) *client.Source {
    tools := make([]client.Tool, 0, len(ops))
    for _, op := range ops {
        spec, call, err := toolOf(op) // the input schema, and how input becomes a request
        if err != nil {
            continue
        }
        tools = append(tools, client.Tool{Spec: spec, Run: func(ctx context.Context, input json.RawMessage) (client.Result, error) {
            return h.callTool(ctx, token, call, input)
        }})
    }
    return client.NewSource("shopnexus", tools...)
}

func (h *Handler) callTool(ctx context.Context, token string, c opCall, input json.RawMessage) (client.Result, error) {
    method, target, body, err := c.request(input)
    // ...
    r, _ := http.NewRequestWithContext(context.WithValue(ctx, toolKey{}, true), method, target, bytes.NewReader(body))
    r.Header.Set("Authorization", "Bearer "+token)
    r.Header.Set("X-Requested-With", "shopnexus-console") // the console API's CSRF header
    rec := &recorder{header: http.Header{}, status: http.StatusOK}
    root.ServeHTTP(rec, r)
    if rec.status < 200 || rec.status > 299 {
        return client.Result{}, fmt.Errorf("%d %s: %s", rec.status, http.StatusText(rec.status), rec.body.Bytes())
    }
    return client.Result{JSON: rec.body.Bytes(), Pending: rec.status == http.StatusAccepted}, nil
}
```

Going through the root handler, rather than calling the services, keeps
every check a console request has: the request validator, the console's
guard, the gate (capabilities, role, approvals) and the call's record. The
gate takes a turn token only from a request marked `toolKey`, so the token
is no credential outside the process.

## 3. Sending a turn

The server keeps the history and sends all of it on every turn; den keeps
nothing between turns but the workspace.

```go
req := api.TurnRequest{
    ConversationID: conversation.ID.String(),
    TurnID:         turn.ID.String(),
    Instructions:   instructionsOf(agent), // the agent's instructions + the console's conventions
    History:        history,               // every stored message
    Model:          route.model,           // model and gateway key per turn,
    ModelKey:       route.key,             // so each caller's budget applies
    Deadline:       turn.DeadlineAt,
}
tools := h.Tools(catalog.Granted(turn.Capabilities, turn.Role), token)
stream, err := runtime.Start(runCtx, req, tools)
// client.ErrBusy: a turn is already running in this conversation.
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

`Events` runs the turn's calls as they come, each in its own goroutine,
and yields the rest:

```go
for e := range stream.Events() {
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
}
res, err := stream.Result() // the usage, the stop reason (done, stopped, context_full, ...) and any error
```

A running turn is controlled with `runtime.Pause`, `Stop` or `Steer`, which
name the conversation and the turn.

## 5. What the model sees and does

den lists the turn's tools in the system prompt:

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

A call the API refuses reads as its status line, then the body:

```
409 Conflict: {"code":"ORDER_STATE","message":"order is in state shipped"}
```

An empty answer reads `ok`, and a pending result (the 202 of a held
change) `accepted, not finished yet`, so a queued change is not reported
as done.

## 6. Holding changes for approval

den only labels a tool `[approval]`; holding the change is the API's job.
The server's gate sits in front of the console API, so a tool's request
meets it as any request with a turn token does:

```go
if !fromTool(r.Context()) { // a turn token from outside the process
    httpx.WriteError(w, r, log, domain.ErrTokenInvalid)
    return
}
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

- **The `shopnexus` tools** are the operations this turn may call. The
  server lists them from its catalog when the turn starts and sends them
  with the turn; each call comes back to the server as a `call` event and
  runs as a request through the server's own handler. Updated 2026-12-01:
  before, den called the REST API itself from a sources file and a catalog
  endpoint; now den holds no ShopNexus code, address or token. The model
  runs them as `shopnexus <op> name=value ...` or with one JSON object
  ("Tool sources"). Nothing needs a new build of den when the API changes.
- **Capabilities.** Each console operation in the server's OpenAPI names
  one, `x-capability` (`tickets.read`, `accounts.suspend`, ...), or `none`
  for what an agent never calls (sign-in, members, settings, the agent's
  own endpoints). An agent (the console's agent settings) holds a set of
  capabilities; a turn may call an operation when its agent holds the
  capability and the staff member's role allows the route. Parameters are
  not looked at; the handler's own checks (a record the member may not see
  is 404) still apply.
- **The turn token** is minted per turn, stored hashed with the turn, and
  valid while the turn runs and until its deadline. It never leaves the
  server: tool handlers add it, and the gate refuses it on any request that
  does not come from one.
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
  their console endpoints; `GET /v1/console/agent/operations`, which the
  console shows.
- The tools: each granted operation as a `client.Tool` whose handler calls
  the root handler in process.
- The turn caller: starts turns with den's client, stores each `step` event's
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
  `garage:3900` in both, so `S3_ENDPOINT` is in `agent.env`. The keys
  differ, so they are in compose's `x-agent-env-*` blocks and in
  `templates/agent.yaml`. den needs no route to the server.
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
