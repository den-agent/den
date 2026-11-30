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
allow, in den's catalog format (`tools.Catalog`):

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
