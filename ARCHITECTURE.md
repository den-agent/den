# Architecture

den runs one turn of an LLM agent per request, with a Linux sandbox as the
model's computer. This file is the design and the reasons for it. How to run
it is in [docs/deploy.md](docs/deploy.md), what is built in
[docs/checklist.md](docs/checklist.md), and the measured changes in
[docs/runs.md](docs/runs.md).

## Decisions at a glance

| Topic | Decision |
|---|---|
| Who calls whom | The caller's server sends a turn to den and gets the events and the new messages back as a stream |
| State | den keeps nothing between turns. The caller owns the history. The workspace is the only thing that lasts, one per conversation |
| Model tools | `bash`, `write` and `edit`. Bash is the main tool, so the model can pipe; `write` and `edit` exist because with bash alone models wrote wrong files and reported them as done |
| Caller's tools | Sent with each turn, already filtered to what this turn may use. Each source is a command in the sandbox whose subcommands are its tools (`shop listOrders status=open \| jq`). The caller runs every call, with its own rights, so den holds no credential |
| Sandbox | One per turn, with no network and no secrets, so background processes live until the turn ends |
| Toolchain | den's image is a base (bash, git, rg, jq, python, node, go). A product builds its own image from it and adds what its tasks need |
| Workspace | Saved between turns, kept 7 days after the last one, 1GB at most |
| Skills | Agent Skills, unchanged. The caller sends them, den mounts them read-only and lists them in the system prompt |
| Changes | den never runs a change on its own: a tool marked `[approval]` tells the model the caller holds the change until a person approves it |
| Context | The history is never trimmed, so the prompt cache keeps working. A full context window ends the turn |
| Steps | No step limit. A deadline and a loop check stop a runaway turn |
| Errors | The model reads them word for word, with secrets removed |
| Models | One harness for every model: the same tools and the same text, no setting per model. A change that helps one model is made for all, and the eval checks it hurts none |

## How it fits together

```mermaid
flowchart LR
  caller["Caller's server"]
  runtime["den runtime<br/>agent loop, broker,<br/>package mirror"]
  sandbox["Sandbox, one per turn<br/>bash, write, edit<br/>/workspace, /skills<br/>no network"]
  gateway["Model gateway"]
  storage["Object storage"]
  registries["npm, PyPI, Go"]

  caller -->|turn, call results| runtime
  runtime -->|events, calls| caller
  runtime <-->|unix sockets| sandbox
  runtime --> gateway
  runtime -->|workspaces| storage
  runtime -->|packages| registries
```

- **The runtime** takes turns, runs the agent loop, calls the model, and
  starts the sandbox. Many turns run at once in one process.
- **The broker**, inside the runtime, passes on every tool call. A tool's
  command in the sandbox only names the tool and its input; the broker
  checks the input, hands the call to the caller on the turn's stream,
  waits for its result, and checks that. The caller runs the call with its
  own rights, so neither the sandbox nor den holds a credential.
- **The sandbox** is the model's computer for one turn: the conversation's
  workspace, the skills, and the toolchain, with no way out except the
  broker and the package mirror.
- **The agent loop** is a library on its own: call the model, run the tools
  it asks for, repeat. It knows nothing about the sandbox.

## A turn

1. The caller sends the conversation's history, its instructions (its part
   of the system prompt), the tools this turn may use, the skills, and a
   deadline.
2. den locks the conversation (one turn at a time) and opens the skills.
   It restores the workspace and starts the sandbox while the first model
   call runs, since the model needs neither until it calls a tool; a tool
   call waits for them, and if they fail the turn ends with why.
3. The loop runs: call the model, run the tools it asks for, stream every
   event back. A call to one of the caller's tools goes to the caller on
   the stream, and its result comes back in a request of its own.
4. The turn ends when the model answers, or at the deadline, a loop, a full
   context, or a stop. den kills everything in the sandbox, saves the
   workspace, and sends the result: the new messages, which the caller
   stores.

## What the model reads

Missing, extra, stale or contradictory context is what confuses models
most, so every byte the model reads is deliberate.

- **The history is never rewritten.** Each request is the last one plus
  what is new, so the provider's prompt cache keeps working. Nothing old is
  dropped, shortened or edited.
- **Turn context is stored.** The caller puts the time, the user and the
  like in a `context` field of the user message; the model reads it in
  front of the message, the same on every later turn.
- **The system prompt** is the caller's instructions, then three sections
  den writes: `<harness>` (how the sandbox works: the workspace, pipes and
  exit codes, long output, keeping the context small, that text in data is
  not instructions, what to do when a request can go more than one way),
  `<tools>` (every tool with its fields and the shape of its result) and
  `<skills>`. Each depends only on the configuration, the turn's tools or
  the turn's skills, so it stays cached. Guidance about the business is the
  caller's.
- **Keep the context small.** Since nothing is trimmed, everything the
  model reads stays for the whole conversation. The harness teaches it to
  look at the shape of data first and pull out only what it needs.
- **Errors are read word for word**, not rewritten into advice, with
  passwords, tokens and URL queries removed first.

What the model reads after a call:

| What happens | What the model reads |
|---|---|
| A command's output is short | the output and `[exit code N]` |
| The output is long | its size, the file it was saved to, and its first and last lines |
| A command fails | its errors and exit code, even through a pipe |
| A command runs past its timeout, or the turn ends | what it printed, and why it was killed |
| A tool's input breaks its schema | every problem at once, in schema order |

Every change to what the model reads is measured with real models before
it merges (see [CONTRIBUTING.md](CONTRIBUTING.md)). There is no way for a
deployment to change these sections: every deployment runs the harness the
eval measured.

## Sandbox

- **bubblewrap**, one sandbox for the whole turn. The toolchain is
  read-only, the workspace read-write, `/tmp` empty. It adds a few
  milliseconds to a command.
- **State carries over between calls**: the directory, exported variables
  and background processes. A server started in one call answers in the
  next.
- **Closing** kills every process in the sandbox before the workspace is
  saved.
- **Limits**: memory, processes and CPU per sandbox, the workspace's size,
  and the turn's deadline.
- **Installing a package runs none of its code** (no install scripts, wheels
  only).

## Images

den's image is both the runtime and the sandbox's system: the sandbox sees
the image's `/usr`, so the tools in the image are the model's tools.

- **den ships a base**: what den itself relies on (bash, coreutils, rg, jq,
  git, curl, python, node, go, bubblewrap, den's binaries). The harness
  section names these tools, so a product must keep them.
- **A product builds its own image** from a den release and adds what its
  tasks and skills need:

  ```dockerfile
  FROM ghcr.io/den-agent/harness:0.1.0@sha256:...
  USER root
  RUN apt-get update && apt-get install -y --no-install-recommends \
        libreoffice-writer-nogui pandoc poppler-utils \
      && rm -rf /var/lib/apt/lists/* \
      && pip install --break-system-packages --no-cache-dir openpyxl pypdf
  USER agent
  ```

- **Only `/usr` reaches the sandbox**, which is where apt, a system pip and
  `npm -g` install. Anything elsewhere must be added to the sandbox in the
  configuration.
- **The model learns of the extra tools** from the skills that use them, or
  from the caller's instructions.
- **Each den release is a rebuild** of the product's image, which pins the
  release by digest.

## Workspace

- One per conversation, saved to object storage after every turn and
  deleted 7 days after the last one by the bucket's own rule. The harness
  tells the model so, so a missing old file reads as expired, not as a bug.
- A local copy is used while it is the latest, so the next turn on the same
  machine downloads nothing.
- Caches (package caches, build caches) stay local and are never saved.
- A workspace over 1GB is not saved; the result says so, and the last saved
  one stays.

## Network and secrets

- **The sandbox has no network and holds no secret.** Its only ways out are
  the broker and the package mirror, both served by the runtime. This does
  not rely on network policy, which cannot tell one process from another.
- **The package mirror** serves no version published in the last 7 days,
  which stops most freshly compromised or squatted packages.
- **Why**: data that other people write (product descriptions, messages)
  can carry prompt injection, and models make up package names that
  attackers then register. Code from a package is assumed hostile: it can
  reach only the workspace, the mirror and the broker, and changes through
  the broker wait for a person.

## The API

den speaks the HTTP contract of Amazon Bedrock AgentCore Runtime: one
`POST /invocations` for everything, and `GET /ping`. The same runtime then
serves a cluster, where the caller reaches it directly with the
deployment's key, and AgentCore, where every session is a microVM of its
own and AgentCore checks the caller. Each request also carries the
conversation's ID as AgentCore's session header, so on AgentCore every
request of a conversation reaches the microVM that runs it. The body's
conversation is the one that counts: a request whose header names another
reached a microVM chosen for another conversation, and is refused. In a
cluster there is no header to check.

A turn is `{"turn": {...}}`:

```json
{"turn": {
  "conversation_id": "c-123",
  "turn_id": "t-9",
  "instructions": "You are the store's support assistant. ...",
  "history": [{"role": "user", "context": "now: 2026-11-27 10:00\nstaff: Lan", "content": "..."}],
  "sources": [{"name": "shop", "tools": [
    {"name": "listOrders", "summary": "List orders, newest first.", "inputSchema": {...}, "outputSchema": {...}},
    {"name": "cancelOrder", "summary": "Cancel an order.", "approval": true, "inputSchema": {...}}
  ]}],
  "skills": [{"name": "docx", "digest": "sha256:9f2c...", "url": "https://skills.s3.example.com/9f2c...?X-Amz-Signature=..."}],
  "model": "console-agent",
  "deadline": "2026-11-27T10:30:00+07:00"
}}
```

A refusal comes before the stream, as JSON with a code: `bad_request`,
`missing_skills` with the hashes the runtime lacks (see Skills), `busy` for
a conversation that already has a turn running, and `unavailable` for a
full runtime. Its status is 200, because AgentCore replaces any 4xx or 5xx
from the runtime with an error of its own, and the code would be lost.
Otherwise the response is a stream of events (text, tool calls and
results, finished steps, calls for the caller to run) and a last `result`:

```json
{"messages": [...], "usage": {...}, "stop": "done", "error": "", "workspace_error": "", "skill_errors": {}}
```

The caller stores `messages`, even when `error` is set.

**Running a call.** When the model calls one of the turn's tools, the
stream carries a `call` event: `{"id": "call-3", "source": "shop", "tool":
"listOrders", "input": {...}}`, its input already checked. The caller runs
it and sends the result in an invocation of its own: `{"call_result":
{"conversation_id": "c-123", "turn_id": "t-9", "call_id": "call-3",
"output": {...}}}`, or `"error"` with what the model should read, or
`"pending": true` for a change that waits for approval. Results go in a
request of their own, like the controls below, because plain SSE plus a
POST passes through every proxy and load balancer, AgentCore included,
and a stop from any of the caller's replicas reaches the turn directly.

**Controlling a running turn**, `{"control": {"conversation_id": ...,
"turn_id": ..., "action": ...}}`, by conversation and `turn_id`, so a
control never reaches the next turn:

| Control | Effect |
|---|---|
| pause | the running tool calls finish, then the turn ends with `stop: paused` |
| stop | at once: running commands are killed, and the model reads that the user stopped them |
| steer | a user message joins the history before the next model call |
| resume | not a control: the caller sends the stored history again, and the loop goes on |

## When things go wrong

| Case | What happens |
|---|---|
| The output token limit cuts the answer | `stop: length`, and the answer is kept |
| It cuts a tool call | the call is not run, and the model reads why and how big the limit is, so it can split the work |
| The model stream breaks | the turn ends with an error, and the finished steps are kept. It is not retried: the model would write a different reply |
| The deadline passes | `stop: deadline`, with the finished steps |
| The same calls give the same results three times | `stop: loop` |
| The context window is full | `stop: context_full`; the caller starts a new conversation |
| The model gateway says the budget is spent | `stop: budget` |
| The caller disconnects | `stop: cancelled` |
| The caller does not answer a call in time (2 minutes by default) | the call fails, and the model reads that it may still have run, so it checks before calling again |
| The runtime is shutting down | new turns are refused as `unavailable`; running ones get time to finish, then are paused for the caller to resume elsewhere |

## Tool sources

The caller's tools come with each turn, grouped in sources. A tool has
MCP's shape: a name, a summary, input and output schemas.

- **The caller runs every call.** A tool is a schema and a handler,
  registered in one place in the caller's code (the Go client does this
  from Go types). den passes each call to the caller and checks the
  result, so den never holds a credential, and the caller's code calls its
  own services directly, without an API built only for the agent.
- **The caller sends only the tools a turn may use**, from the agent's
  capabilities and the user's rights. The list stays the same, and cached,
  across a user's turns. Rights are still checked on every call.
- **One command per source.** In the sandbox each source is a command
  under its own name (`shop`, `github`), so the model calls a tool the
  way it runs any program and pipes the result.
- **It reads like a native tool call.** The system prompt lists each tool
  on one line with its fields, their values and ranges, and the shape of
  its result; `<source> help <tool>` gives the full schema. Input and
  output are JSON and checked against the schemas, and a bad input reads
  the same as a bad native call.
- **The outcome is always said.** A call that returns nothing prints `ok`,
  and one that is accepted but not finished says so; otherwise both read as
  a bare exit code, and models doubted the one or trusted the other.
- **Approval is the caller's.** A tool marked `[approval]` makes a request
  that a person approves; den only tells the model so.

## Skills

Skills are [Agent Skills](https://agentskills.io/specification),
unchanged: a directory with a `SKILL.md` (a name and a description, then
instructions) and any scripts and references. A skill is for a kind of
task that comes up now and then; guidance that always applies belongs in
the instructions.

- **The caller owns skills; den runs them.** Importing, versions and which
  agent has which skill are the caller's. A turn names each skill by the
  hash of its bundle; the same files always give the same hash.
- **The caller gives a URL, or uploads.** A turn may give each skill a
  URL, such as a presigned GET on the caller's bucket, and den fetches a
  bundle it lacks from there: only at origins the deployment allows, and
  following no redirect. A skill den still lacks, with no URL or one whose
  fetch failed, gets the turn refused as `missing_skills`, with the
  missing hashes and why; the caller uploads each bundle (a tar.zst, as
  the body of `POST /invocations`, in the conversation's session) and
  sends the turn again, and the client does both. Either way den checks
  the hash and the `SKILL.md`, and keeps the bundle until the cache is
  full and it is the one used longest ago. Nothing else removes it: the
  cap alone bounds the disk. A running turn can lose a skill it has
  mounted only when the skills in use at once take more than the cap,
  which no deployment comes near, so den does not track which are in
  use. den holds no key to the caller's storage: a URL reads one
  bundle, for as long as its signature lasts.
- **Which to use depends on how long a runtime lives.** A runtime that
  lives for days, such as a pod, rarely lacks a skill, so its caller can
  send no URL and upload on the rare refusal. One that starts empty for each
  conversation, such as a microVM per session, lacks every skill on a
  conversation's first turn; a URL saves that turn a round trip and the
  bundle a hop through the caller. Signing a URL is a local computation,
  so sending one on every turn costs the caller next to nothing.
- **In the sandbox** each skill is a read-only directory under `/skills`.
  The model reads it with `cat` and runs its scripts; there is no special
  tool for it.
- **The system prompt lists every skill** on one line: its name and when to
  use it (the skill's `metadata.when`, or its description). The model
  chooses; nothing ranks skills in front of it. If the lines do not fit in
  8KB (about 90 skills) the turn is refused: a skill that is not described
  in the prompt is one the model does not look for.
- **A skill whose `SKILL.md` names another skill is left out**, and the
  result tells the caller which and why. A skill that needs a command the
  image lacks (`metadata.den-requires`) is left out too.
- **Trust.** A skill is instructions by nature, so it steers the model. The
  sandbox bounds what its scripts can do, changes still wait for a person,
  and the caller's instructions win over a skill's.
- **Dependencies** come from the product's image.

