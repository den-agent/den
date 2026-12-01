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
| Caller's tools | Tool sources: each source is a command in the sandbox whose subcommands are its tools (`shop listOrders status=open \| jq`). The call itself is made outside the sandbox |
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

  caller -->|turn| runtime
  runtime -->|events, tool calls| caller
  runtime <-->|unix sockets| sandbox
  runtime --> gateway
  runtime -->|workspaces| storage
  runtime -->|packages| registries
```

- **The runtime** takes turns, runs the agent loop, calls the model, and
  starts the sandbox. Many turns run at once in one process.
- **The broker**, inside the runtime, makes every tool call. A tool's
  command in the sandbox only names the tool and its input; the broker
  checks the input, calls the caller's API with the turn's token, and
  checks the result. The sandbox never sees the token or builds a request.
- **The sandbox** is the model's computer for one turn: the conversation's
  workspace, the skills, and the toolchain, with no way out except the
  broker and the package mirror.
- **The agent loop** is a library on its own: call the model, run the tools
  it asks for, repeat. It knows nothing about the sandbox.

## A turn

1. The caller sends the conversation's history, its instructions (its part
   of the system prompt), a token for the turn's user, and a deadline.
2. den locks the conversation (one turn at a time), restores its
   workspace, lists the tools of each source, opens the skills, and starts
   the sandbox.
3. The loop runs: call the model, run the tools it asks for, stream every
   event back.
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

`POST /v1/turns`, with the deployment's key:

```json
{
  "conversation_id": "c-123",
  "turn_id": "t-9",
  "instructions": "You are the store's support assistant. ...",
  "history": [{"role": "user", "context": "now: 2026-11-27 10:00\nstaff: Lan", "content": "..."}],
  "token": "<the turn's token>",
  "skills": [{"name": "docx", "digest": "sha256:9f2c...", "url": "https://..."}],
  "model": "console-agent",
  "deadline": "2026-11-27T10:30:00+07:00"
}
```

A bad request gets 400, a conversation that already has a turn running
409, and a full runtime 503, before the stream starts. Then the response is
a stream of events (text, tool calls and results, finished steps) and a
last `result`:

```json
{"messages": [...], "usage": {...}, "stop": "done", "error": "", "workspace_error": "", "skill_errors": {}}
```

The caller stores `messages`, even when `error` is set.

**Controlling a running turn**, by conversation and `turn_id`, so a control
never reaches the next turn:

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
| A tool source cannot list its tools | that source is down for the turn: the model reads so, and the other sources work |
| The runtime is shutting down | new turns get 503; running ones get time to finish, then are paused for the caller to resume elsewhere |

## Tool sources

A deployment gives den tool sources. Each holds tools in MCP's shape (a
name, a description, input and output schemas) and runs them outside the
sandbox: an HTTP API (from an OpenAPI document or a catalog the API serves
per caller).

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
- **The tool list is read at the start of a turn**, from the user's rights,
  so it stays the same, and cached, across a user's turns. Rights are still
  checked on every call.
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
  hash of its bundle and a URL to fetch it from. den fetches a hash once,
  checks it, and keeps it; the same files always give the same hash.
- **Only URLs from allowed origins are fetched**, since den fetches from
  inside the cluster.
- **In the sandbox** each skill is a read-only directory under `/skills`.
  The model reads it with `cat` and runs its scripts; there is no special
  tool for it.
- **The system prompt lists every skill** on one line: its name and when to
  use it (the skill's `metadata.when`, or its description). The model
  chooses; nothing ranks skills in front of it. If the lines do not fit in
  8KB (about 90 skills) the turn is refused: a skill that is not described
  in the prompt is one the model does not look for.
- **A skill that cannot be fetched is left out**, and the result tells the
  caller which and why. A skill that needs a command the image lacks
  (`metadata.den-requires`) is left out too.
- **Trust.** A skill is instructions by nature, so it steers the model. The
  sandbox bounds what its scripts can do, changes still wait for a person,
  and the caller's instructions win over a skill's.
- **Dependencies** come from the product's image.

