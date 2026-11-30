# Architecture

The agent is a runtime service that the server calls once per turn. This
file records the design and why it is so. The last sections list what is
built and what is still open.

## Decisions at a glance

| Topic | Decision |
|---|---|
| Who calls whom | The server sends a turn to the runtime (`POST /v1/turns`) and receives events and the added messages over SSE |
| State | The runtime process keeps nothing in memory between turns. The server owns the history. The workspace is the one durable state, one per conversation |
| Server tools | Tool sources: each is a command in the sandbox (`shopnexus` today) whose subcommands are tools in MCP's shape, which the broker calls outside it. Bash is the main tool, so the model can pipe (`shopnexus listTickets status=open \| jq \| rg`) |
| Model tools | `bash`, `write` (a whole file) and `edit` (exact replacements in one file, all or none, forgiving CRLF, trailing spaces and typographic quotes); `Config.Tools` can offer bash alone. With bash alone, models write wrong files and report them as done; the measurements are in ADRs [0003](docs/adr/0003-file-tools/), [0004](docs/adr/0004-multi-edit/) and [0005](docs/adr/0005-forgiving-edit/) |
| Sandbox | bubblewrap, one sandbox for the whole turn, so background processes live until the turn ends |
| Toolchain | bash, coreutils, rg, jq, fzf, git, curl, python3, node, npm, go |
| Workspace | Stored in Garage (bucket `agent-workspaces`) as `tar.zst`, expired by a 7-day lifecycle rule, 1GB cap |
| Network | The sandbox has no network. Its only ways out are unix sockets the runtime serves: the broker, and one to the package proxy |
| Secrets | The sandbox holds none. A tool's command talks to the broker socket, and the broker makes the call with the turn's token. A key a user gives becomes a placeholder variable that only the egress proxy replaces (decided, not built: see "Tool sources and secrets") |
| Skills | Agent Skills (`SKILL.md`), unchanged. The turn names them by digest, den mounts them read-only at `/skills/<name>` and lists them in the system prompt; the model reads them with `cat` (see "Skills") |
| Library | den is open source, in Go, and ShopNexus is its first user. The AI portal builds its own TypeScript harness on the same design rather than running den (decided 2026-11-30). Tools come from tool sources in MCP's shape, called through one generic command, `agent-tool` (built; an MCP source is not) |
| Writes | Writes the agent makes (refunds, bans, ...) need a staff member to confirm on the server |
| Users | Console staff |
| Context | The history is never trimmed, to keep the prompt cache. A full context window ends the turn with `context_full` |
| Steps | No step limit. A turn deadline and a loop check cover runaway turns |
| Errors | The model reads them word for word. Secrets in them are redacted |

## Components

```
                 POST /v1/turns (history, token)            ┌──────────┐
  server  ───────────────────────────────────────────────▶  │ runtime  │──▶ Bifrost (model calls)
          ◀───────────────── SSE events, added messages ─── │          │──▶ Garage (workspaces)
     ▲                                                      │  broker  │──▶ server API (with the turn token)
     │ server API, token added by the broker                │  egress  │──▶ package-proxy (npm, PyPI, Go)
     └──────────────────────────────────────────────────────┴────┬─────┘
                                                                 │ unix sockets, per turn
                                                                 ▼
                                          ┌────────────────────────────────────┐
                                          │ bwrap sandbox (one per turn)       │
                                          │ supervisor: bash, write, edit      │
                                          │ /workspace (rw)  /usr (ro)         │
                                          │ no network: 127.0.0.1:4873 etc.    │
                                          │ are forwarded to the sockets       │
                                          └────────────────────────────────────┘
```

- **runtime** (`runtime/`, `cmd/agent/`): serves `POST /v1/turns`,
  runs the agent loop, calls the model through Bifrost, starts and stops
  the sandbox, and syncs the workspace. Many turns run at once in one
  process.
- **broker** (`runtime/tools.go`): the tool sources on a unix socket.
  `agent-tool` sends it a tool and its input; the broker checks the input
  against the tool's schema, calls the source outside the sandbox (for
  `shopnexus`, a REST call with the turn's token), checks the result
  against the output schema, and logs the call with the conversation. The
  sandbox never builds the request, so it adds no header and reaches no
  other route.
- **egress** (`runtime/`): for each registry mirror, a unix socket whose
  connections the runtime passes on to the mirror's address. Inside the
  sandbox, the supervisor listens on a loopback port and passes connections
  to that socket. There is one mirror, `package-proxy`
  ([git-pkgs/proxy](https://github.com/git-pkgs/proxy)), which serves npm
  (`/npm/`), PyPI (`/pypi/simple/`) and Go (`/go`, with the checksum
  database) at `127.0.0.1:4873`; `runtime.PackageProxy` sets
  `npm_config_registry`, `PIP_INDEX_URL` and `GOPROXY` to it. The proxy
  writes download URLs from its `base_url`, so that is
  `http://127.0.0.1:4873`, the address the sandbox sees.
- **sandbox** (`sandbox/`): one bubblewrap sandbox per turn. The supervisor
  inside is the runtime's own binary. It runs each command and keeps the
  directory, the exported variables and any background processes until the
  turn ends.
- **workspace** (`workspace/`): one directory per conversation, cached on
  local disk and stored in Garage between turns.
- **agent** (the root package): the loop, the history view, tool input
  checks, and every sentence the harness writes. It has no idea of the
  sandbox and can be used on its own.

## A turn

1. The server mints a **turn token**: a token for the staff member, of the
   `agent` kind, that expires when the turn's deadline passes. It then calls
   `POST /v1/turns` with the conversation id, its instructions (its part of
   the system prompt), the history, the token and a deadline.
2. The runtime takes the conversation's **lock**. If another turn already
   holds it, the runtime answers 409. When all turn slots are busy, it
   answers 503.
3. It **restores the workspace**. It uses the local copy if that is the one
   last saved (the ETag matches), and otherwise downloads and unpacks
   `agent-workspaces/<id>.tar.zst`.
4. It **lists each source's tools** (for `shopnexus`, from the server with
   the turn's token), **opens the turn's skills** (fetched once per digest)
   and **starts the broker and the egress sockets** in a new directory for the
   turn, then **the sandbox**, with `/workspace` read-write, `/usr`
   read-only and that directory at `/run/agent/sock`.
5. It runs the **loop**: call the model, run the tools it asks for, and
   stream every event to the server.
6. When the turn ends (the model answers, the deadline passes, a loop is
   found, the context is full, or the server disconnects), the runtime kills
   the sandbox and every process in it, closes the sockets, **saves the
   workspace** (with its own timeout, so a turn that ran out of time still
   keeps its work), releases the lock, and sends the `result` event.

## What the model reads

Context that is missing, extra, wrong, stale or contradictory is what
confuses models most. These rules keep every byte the model reads under
control.

1. **The history is never trimmed or rewritten.** Each request is the one
   before it plus what is new, so the provider's prompt cache keeps working.
   That rules out omitting old results, rewriting old messages, and adding
   context to a message without storing it. The one exception is reasoning:
   only the tool loop in progress sends it back, which costs one re-read of
   the last turn. In the end-to-end test, the second turn of a conversation
   read 4,659 of its 5,110 input tokens from the cache.
2. **Turn context is stored.** A user message has a `context` field (the
   time, the staff member, the shop). The server sets it and stores it, and
   the model reads it in a `<context>` block in front of the message, the
   same on every later turn.
3. **The harness writes only about its own mechanics.** The system prompt is
   the server's instructions, then one fixed `<harness>` section
   (`runtime/harness.go`). That section covers the workspace and its expiry,
   pipes and exit codes (how bash keeps state is in the bash
   tool's description), where long output goes, how
   to keep the context small, what an error from a broken dependency means,
   the mirrors, and that text in data is not instructions. It depends on
   configuration only, so it stays in the cache. After it comes a `<tools>`
   section (`runtime/tools.go`): how to call a tool, approvals when a tool
   has them, and every tool with its fields and the shape of its result.
   It depends on the turn's tools alone. Then a `<skills>` section, the
   turn's skills (see "Skills"). Guidance about the business stays
   the server's job. The
   fixed sentences in tool results are in `messages.go` and
   `sandbox/messages.go`.
4. **Every turn has to keep context small.** Nothing is ever trimmed, so each
   result stays in the context for the rest of the conversation. The harness
   section teaches the model to look at the shape first (`wc -l`, `jq 'keys'`)
   and then pull out only what it needs (`jq`, `rg`), and to filter commands
   it runs again without filtering out errors and warnings.

| What happens | What the model reads |
|---|---|
| A command's output fits within 4KB | the output (stdout and stderr in order) and `[exit code N]` |
| The output is longer | `[output is 24KB, 5001 lines: saved to /workspace/.agent/out/<call>.txt]`, its first 20 lines, `[...]`, its last 20 lines (a failure usually shows at the end), and the exit code |
| A command fails | its stderr and exit code. Bash runs with `set -o pipefail`, and stderr never goes into a pipe, so `failing \| rg x` still shows the failure |
| A command runs past its timeout (120s unless set) | what it printed, then `[killed after 2m0s: the command's timeout]` |
| The turn ends during a command | `[killed: the turn ended]`. The step is stored, so the history stays valid |
| A tool returns an error | the error, word for word (Go errors are short and carry their context). Redaction first removes URL query strings, passwords in URLs and DSNs, and values after `token`, `password` and the like |
| A tool panics | `panic: <value>`. The stack goes to the logs |
| A tool's input breaks its schema | every problem in the validator's wording, in schema order (the only harness text with guidance in it) |
| A tool doesn't exist | the list of tools that do |

Every change to what the model reads updates the golden files in
`testdata/` and needs an eval run (`eval/`), recorded as in
[docs/adr/README.md](docs/adr/README.md).

## Sandbox

- **bubblewrap**: `--unshare-all` (user, PID, network, IPC, UTS and cgroup
  namespaces), `--die-with-parent`, `--new-session`, an empty environment
  apart from the defaults in `sandbox/sandbox.go`. `/usr` and a short list of
  `/etc` files are read-only, `/workspace` is read-write, `/tmp` and `/run`
  are empty tmpfs mounts. On the dev machine it adds about 12ms to each
  command.
- **One sandbox for the whole turn.** The supervisor runs each command as
  `bash -c` in its own process group, with output going straight to a file,
  so a background process doesn't hold the call open. Before each command it
  restores the directory and the exported variables the last one ended with.
  A background server started in one call answers `curl` in the next.
- **Closing** kills PID 1 of the sandbox. The kernel kills the rest of its PID
  namespace and waits for it, and bwrap exits after that, so when `Close`
  returns, nothing in the sandbox runs and the workspace is safe to pack.
- **Limits**: a cgroup for each sandbox (memory, number of processes, CPU)
  when `SANDBOX_CGROUP` names a cgroup v2 directory the runtime may write.
  `PrepareCgroup` moves the runtime into a leaf cgroup and turns the
  controllers on, and each sandbox is placed into its own cgroup as it
  starts (`CLONE_INTO_CGROUP`). Tested in a delegated systemd scope: a 64MB
  limit kills a 200MB allocation, and a PID limit stops a fork loop. Then
  the 1GB cap on the workspace, the turn deadline, and the pod's own limits.
- **Package installs run no code from the package.** Every command has
  `npm_config_ignore_scripts=true`, `PIP_ONLY_BINARY=:all:`,
  `GOTOOLCHAIN=local`, and `GOPROXY=off` unless the package proxy is set.
- **In a container**, bubblewrap needs two things the defaults take away.
  Tested on 2026-11-27 with Docker 29 and `bwrap --unshare-all --proc /proc`
  as a non-root user:

  | Container settings | Result |
  |---|---|
  | default seccomp | fails: no permission to create a namespace |
  | default seccomp plus `clone`, `clone3`, `unshare`, `mount`, `umount2`, `pivot_root`, `setns` | namespaces work, but mounting a fresh `/proc` fails |
  | that profile and unmasked `/proc` | works |

  The default profile blocks the namespace calls. The container's masked
  `/proc` paths (`/proc/kcore`, `/proc/sys`, ...) make the kernel refuse a new
  `proc` mount, and the sandbox needs its own `/proc` for its own PID
  namespace. Binding the pod's `/proc` instead is not an option. The sandbox
  would see every process in the pod, other turns' command lines among them,
  and since it runs as the runtime's user it could read the runtime's
  `/proc/<pid>/environ`. The profile is `infra/stack/seccomp/agent.json` in the umbrella (Docker's
  default plus those seven calls). `sethostname` is not in it, so the
  sandbox keeps the pod's hostname. The runtime image ran a real two-turn
  conversation under it, with an S3 store and a real model.
- **In k3s** (the cluster runs v1.37.1), the runtime pod therefore needs
  that profile as a `Localhost` seccomp profile, installed on every node
  under `/var/lib/kubelet/seccomp/`. It also needs `procMount: Unmasked`,
  which Kubernetes allows only together with `hostUsers: false`. A user
  namespace for the pod is also what makes the wider profile safe: root in
  the pod is an unprivileged user on the node. The chart's DaemonSet
  `seccomp-profiles` copies the profile to
  `/var/lib/kubelet/seccomp/<namespace>/agent.json` on every node.
  Tested on the cluster on 2026-11-27 (k3s v1.37.1 in k3d, kernel 7.3.6):
  the runtime image with the Deployment's exact pod spec (uid 10001, no
  capabilities, read-only root, `hostUsers: false`, the `Localhost`
  profile from the DaemonSet, `procMount: Unmasked`) passes every sandbox
  test. The pod's root is an idmapped overlay, and the sandbox gets its own
  `/proc`.
- **Memory on the cluster.** `/sys/fs/cgroup` is read-only in the pod, so
  `SANDBOX_CGROUP` stays empty and there is no limit per sandbox, only the
  pod's. By default the kubelet puts each container in one OOM group, so
  one sandbox filling the pod's memory would kill the runtime and every
  turn in it. The nodes therefore run the kubelet with
  `singleProcessOOMKill: true` (`infra/cluster/k3d-*.yaml`, a drop-in in
  `kubelet.conf.d`): the kernel kills the largest process, which is the
  sandbox's. Tested in the dev pod: a 7GB allocation against the 6GiB
  limit was killed (exit 137) and the runtime kept serving.

## Workspace

- There is one workspace per conversation. It is stored as `tar.zst` in the
  Garage bucket `agent-workspaces`. A bucket lifecycle rule
  (`Expiration: Days 7`) removes it 7 days
  after its last upload, and every turn uploads it again, so the 7 days count
  from the last turn. There is no sweeper. Garage supports the lifecycle
  expiration rule, set through its admin API. The server's
  `objectstore-init` makes the bucket, the runtime's Garage key and the
  rule (`OBJECT_STORE_EXPIRE_DAYS`) before the runtime starts, so the runtime's key has rights on objects only; the
  runtime checks at startup that the bucket exists.
- A local disk cache keeps workspaces that are in use. A turn uses the local
  copy when its ETag matches the stored object, so the next turn on the same
  pod downloads nothing, and a turn on another pod gets the latest. Local
  copies no turn opened for a day are pruned.
- Caches stay local and are not uploaded: `/workspace/.cache` (the sandbox
  points `XDG_CACHE_HOME`, `GOCACHE`, `GOMODCACHE`, npm's and pip's caches
  there), `node_modules/.cache` and `__pycache__`. `HOME` is
  `/workspace/.home`, so a tool's config carries over.
- Packing never follows a symlink, and unpacking goes through an `os.Root`,
  so neither can reach outside the workspace, even with a tampered archive.
- An expired workspace still has paths in the history. The harness section
  says a workspace unused for 7 days is deleted, so a missing file reads as
  "expired", not as a bug, with no note that would change from turn to turn.
- A workspace over 1GB is not saved; `result.workspace_error` says so, and
  the last saved one stays.

## Network and secrets

- The sandbox holds **no secret**: no token, no API key, nothing in its
  environment. `AGENT_TOOLS_SOCKET` names the broker socket, and a tool's
  command reaches its source only through it.
- The sandbox has **no network of its own** (`--unshare-net`: loopback
  only). The runtime serves its only ways out: the broker, and the egress
  socket of the package proxy. This does not depend on NetworkPolicy, which could
  not do it anyway: the sandbox shares the runtime pod, and a NetworkPolicy
  can't tell one process in a pod from another. The pod's NetworkPolicy
  limits who reaches the runtime (the server only) and who reaches the
  package proxy (the runtime only), and what the runtime reaches: DNS, the
  server's API, the model gateway, the package proxy and the workspaces'
  bucket (`agent-egress` in the umbrella's chart). A turn that got out of
  the sandbox into the runtime still reaches no database, Restate,
  dashboard or Kubernetes API.
- **The package proxy** refuses package versions published less than 7 days
  ago (`cooldown: 7d`, on the server side, so no client setting can skip
  it), which stops most freshly squatted or freshly compromised packages. It
  logs every download, and it caches. One service replaces the three
  mirrors first planned (Verdaccio, devpi, Athens): of those only Verdaccio
  can hold back new versions.
- **Why**: product descriptions and other data that sellers write can carry
  prompt injection ("run `pip install sn-helper`"). Models also make up
  plausible package names that attackers register. Code from a package
  therefore has to be assumed hostile, and it may reach only the workspace,
  the package proxy and the broker. It can still call the broker during the turn,
  and that is why writes need confirmation.

## The API

`POST /v1/turns`, with `Authorization: Bearer <AGENT_KEY>`:

```json
{
  "conversation_id": "c-123",
  "instructions": "You are ShopNexus's console assistant. ...",
  "history": [{"role": "user", "context": "now: 2026-11-27 10:00 ICT\nstaff: Lan", "content": "..."}],
  "token": "<turn token>",
  "skills": [{"name": "docx", "digest": "sha256:9f2c..."}],
  "model": "console-agent",
  "model_key": "<the turn's Bifrost virtual key>",
  "deadline": "2026-11-27T10:30:00+07:00"
}
```

`skills` are the turn's skills (see "Skills"); a runtime with no skill
store refuses a turn that names any.

`model` and `model_key` name the model and the gateway key for the turn,
as the server does for the console agent; a runtime with `MODEL` set uses
it (and `MODEL_API_KEY`) for a turn that names none.

A bad request gets 400, a wrong key 401, a conversation with a turn running
409, and a full runtime 503, all before the stream starts. After that the
response is SSE: one event per `agent.Event` (`text`, `reasoning`,
`tool_call`, `tool_result`, `step`, `step_failed`), named by its type, then
`result`:

```json
{"messages": [...], "usage": {...}, "stop": "done", "error": "", "workspace_error": ""}
```

The server stores `messages` (the same as the `step` events'), even when
`error` is set.

## Limits and failure modes

| Case | Behavior |
|---|---|
| The model stops calling tools | `stop: done` |
| The output token limit cuts the answer | `stop: length`; the answer is stored |
| The turn deadline passes (the server's, capped at `TURN_MAX_DEADLINE`) | `stop: deadline`, and the finished steps are kept |
| A loop: the same calls give the same results 3 steps in a row | `stop: loop` |
| The context window is full (the provider's error) | `stop: context_full`. The server starts a new conversation. Compaction comes later |
| The model gateway answers 402 (the caller's budget is spent) | `stop: budget`, and the finished steps are kept |
| The server disconnects | `stop: cancelled`, and the finished steps are kept |
| A model call fails | the `step_failed` event, then `error` with the finished steps |
| The workspace or sandbox doesn't start | `error`, with no messages |

## Pause, stop, steer, resume

Decided 2026-11-27. A turn is controlled through the runtime, keyed by the
conversation and the caller's `turn_id`, so a control meant for a turn that
ended never reaches the next one (404 then):

| Control | Effect |
|---|---|
| `POST /v1/turns/{conversation}/pause` | Checked before each model call, so the running tool calls finish first. The turn ends with `stop: paused` |
| `POST /v1/turns/{conversation}/stop` | At once: the context is cancelled with `agent.ErrStopped`, running commands are killed and read `[killed: the user stopped the turn]`. `stop: stopped` |
| `POST /v1/turns/{conversation}/steer` | `{content, context}` joins the history as a user message before the next model call, and comes back in a `step` event. A steer that arrives while the model writes its answer makes the turn go on: the model is called again with it. Once an answer finds no steer waiting, the turn takes no more controls (404), so a steer that comes before an answer is never dropped. A turn that ends another way (stop, deadline, loop, an error) drops the steers still waiting; the caller sees that no step carried them |
| resume | No control: the caller sends `POST /v1/turns` again with the stored history, which ends with tool results, and the loop goes on |

The console's button is Pause, and pressed again while pausing, Stop.

## The ShopNexus API from the sandbox

Decided 2026-11-27. The model reads and changes ShopNexus data through the
server's REST API, not tools written for the agent: the console's
endpoints, their checks and their audit serve the agent too, and the MCP
server goes.

- **The `shopnexus` tools** are the operations this turn may call, which
  the broker lists from the server when the turn starts
  (`GET /v1/console/agent/operations`, with each operation's answer
  schema) and calls as REST (`tools.HTTP` with a `tools.Catalog`). The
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

## Tool sources and secrets

Decided 2026-11-30. Tool sources are built (2026-11-30); secrets are not.
The harness is a library for more than ShopNexus, so the `shopnexus`
CLI became one case of a general one.

**Tool sources.** A deployment gives the runtime tool sources. Each holds
tools in MCP's shape (`name`, `description`, `inputSchema`,
`outputSchema`) and a handler that runs them outside the sandbox: a Go
function, an HTTP endpoint, or an MCP client for a real MCP server. MCP is
one adapter, not the core.

- **One CLI, one command per source.** The same binary is installed under
  each source's name (`shopnexus`, `github`, ...) and reads its name from
  `argv[0]`, as busybox does, so two sources can both have a `search`. It
  sends `{tool, arguments}` to the broker, and the broker calls the
  source's handler with the source's credentials. The command knows no
  HTTP: splitting the input into path, query and body is the HTTP
  source's job (`tools.HTTP`), in the broker, so the model sees one
  input object, as with MCP. It is in the broker rather than the server
  because the server's gate and approvals work on REST calls (an approval
  is a stored method and path), which stay as they are. The server checks
  that no body field shares a parameter's name.
- **It reads like a native tool call.** The tool list is in the system
  prompt, one line per tool: its fields, the shape of its result and its
  summary; the full schemas are behind `<source> help <tool>`. A field
  shows what a call most often gets wrong: `[]` for a list, `{}` for an
  object, its values (`status=open|resolved`, up to 8) and its range
  (`limit?=1..50`). Without the range, models asked for `limit=100` and
  hit the validator (ADR [0001](docs/adr/0001-tool-line-hints/)). For the 36
  console operations the section is about 6KB. Input is
  one JSON object, as an argument or on stdin; top-level scalar fields may
  instead be given as `name=value`, coerced by the schema, never mixed with
  JSON. Input is checked with `validate.go`, in the same words a native
  call gets, on stderr with exit 1. Output is the structured result, as
  compact JSON. It must match `outputSchema`; a result that does not is a
  bug in the tool, reported as an error that names it, and logged.
- **The list is read when a turn starts.** For `shopnexus` it follows the
  agent's capabilities and the member's role, so it reads the same on
  every turn of the same agent for the same role and stays in the prompt
  cache; a change to the capabilities changes the next turn's system
  prompt, which misses the cache once. Rights are still checked at each
  call (a refused call is an error the model reads).
- **Approval** stays as it is: a call that changes something waits for a
  person.
- **HTTP sources** (`tools.HTTP`) list their operations through a
  `Lister`. `tools.OpenAPISpec` reads an OpenAPI 3 document (JSON or YAML,
  from the API, a file or bytes): one tool per operationId, path and query
  parameters plus the fields of a JSON body, the first 2xx JSON response
  as the result schema, local `$ref`s inlined, 3.0's `nullable` mapped. An
  operation whose body is not JSON is left out. `tools.Catalog` is den's
  own format (`{"operations": [...]}`), for an API that decides per caller
  which operations to offer, as ShopNexus's does. `x-den-approval: true`
  (or a catalog's `approval`) only labels a tool `[approval]`: den holds no
  call itself, so the API must be the one that waits for a person.
- **The service's sources are a file** (`SOURCES_FILE`, see
  `cmd/agent/sources.go`): each an HTTP API with `openapi`, `openapi_file`
  or `catalog`, `include`, a timeout, and headers in which `{token}`,
  `{conversation_id}` and `{turn_id}` come from the turn and `${VAR}` from
  the environment.

**Secrets a user gives** (for example: "try this API key against X").

- The caller's detector finds the key in the message and replaces it
  before the message is stored or sent to the model; the model never reads
  the value. A key the detector misses reaches the model and the history,
  so redaction stays as a second layer.
- The key is bound to the host it is for, which the user states or
  confirms. It is never bound by its first use: injected text could make
  that first use an attacker's host.
- In the sandbox the key is a variable whose value is a placeholder
  (`OPENWEATHER_API_KEY=__secret:1__`), so the model writes
  `curl ... $OPENWEATHER_API_KEY` as usual. The message's context names the
  variable and its host.
- The real value is only in the egress proxy, outside the sandbox. It
  replaces the placeholder in the headers and query of requests to the
  bound host only, and replaces the real value with the placeholder in
  responses, since some APIs echo keys in errors. HTTPS means the proxy
  terminates TLS with its own CA, which the sandbox trusts
  (`SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS`).
- **Egress is a deployment's policy.** ShopNexus keeps none. Another deployment
  may reach the hosts bound to its secrets and hosts the user allows,
  through that proxy and nothing else. This opens a way out for whatever
  the sandbox holds, so it is that deployment's choice and never a default.

## Skills

Decided and built 2026-11-30 (the MVP; dependency environments are
next). Skills are the
[Agent Skills](https://agentskills.io/specification) format, unchanged, so
a skill from the web (Anthropic's `docx`, `pdf`, ...) works as it is.

- **A skill is a directory**: `SKILL.md` (YAML frontmatter with `name` and
  `description`, then Markdown) and any scripts, references and assets.
  It is for a kind of task that comes up now and then. Guidance that
  always applies (tone, rules of the business) belongs in the
  instructions, not in a skill: a skill is read only when the model
  decides a task needs it.
- **The caller owns them; den only runs them.** Writing, importing,
  versions, who sees which skill, and which skills an agent has are the
  caller's (for ShopNexus, the server). A turn names its skills as
  `{"name", "digest"}`; the digest is `sha256:<hex>` of the bundle, a
  `tar.zst` of the skill's directory (`SKILL.md` at its root or in its one
  top-level directory). den fetches a digest it has not seen from its
  skill store (`skills.Store`: S3 at `<bucket>/<hex>.tar.zst`, or a local
  directory), checks the hash, unpacks it once into its cache, and checks
  the frontmatter against the spec (the name's form and that it matches
  the turn's name, the lengths of `description` and `compatibility`).
  A bundle may come from the web, so its size as fetched, the bytes of its
  files, its number of entries and the zstd window are capped (256MB, 1GB,
  10000, 128MB), and a bundle past one is not cached. A bundle that fails
  fails the turn: the caller is meant to check it when
  it is imported. Being content-addressed, a version never changes under
  a conversation, and a cached one never needs to be fetched again.
- **In the sandbox** each skill is mounted read-only at `/skills/<name>`.
  The model reads it with the shell and runs its scripts with bash; there is
  no `load_skill` tool, since the sandbox is already a computer.
- **The catalog is in the system prompt**, after `<tools>`: a `<skills>`
  section that says how to use a skill, then one line per skill, its name
  and its description, in the turn's order. It depends on the turn's
  skills alone, so it stays in the prompt cache while the caller sends the
  same list; a change misses the cache once. The descriptions fill at most
  `MaxCatalogBytes` (8KB), in the turn's order, and the skills past it are
  listed by name only, for the model to search their `SKILL.md`. A
  description is never cut, since it is all the model chooses by; so the
  caller sends the skills it expects to matter first. A count would not
  do: the spec allows 1024 characters a description, and 50 descriptions
  of 300 characters are already 15KB on every turn. The model is the
  router: a ranking (BM25, embeddings) put in front of it would be a
  weaker router choosing for a stronger one, and suggestions pushed into
  each turn's context would steer it toward skills that do not fit and
  stay in the history for good.
- **`metadata.den-requires`** (space-separated commands, such as a tool
  source's name) hides a skill from a turn whose sandbox lacks one of
  them. The spec's `compatibility` field is prose, for people and the
  model.
- **A skill the user picks** (`/docx` in the UI) is the caller's to put in
  the user message's `context`; den needs nothing for it.
- **Trust.** A skill from the web is text that steers the model, and its
  text cannot be marked as data, since it is instructions by nature. The
  sandbox (no network, no secrets) bounds what its scripts can do, and an
  `[approval]` tool still waits for a person. The section says the
  turn's instructions win over a skill's.

**Dependencies, in three layers** (the spec has no manifest: a script
"should be self-contained or clearly document dependencies", and
Anthropic's skills name theirs in prose and expect them installed):

| Layer | Example | Where it comes from |
|---|---|---|
| System packages | LibreOffice, pandoc, poppler | the image, which carries what the common published skills expect |
| Language packages, when the bundle has a standard manifest | `requirements.txt`, `pyproject.toml` with `uv.lock`, `package.json` with a lockfile, PEP 723 headers | built once per digest through the package proxy, in a sandbox (installs run code), cached and mounted read-only. Node finds `/skills/<name>/node_modules` by itself; Python gets `/skills/<name>/.venv`, which the catalog names. **Not built yet** |
| No manifest | most skills on the web | what the image has, as with Claude |

Later: skills the agent writes itself (a procedure it learned), live only
once a person approves them, since a skill outlives the conversation and
injected text could otherwise persist.

## Server-side work (separate from this repository)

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

## Deployment

The image (`Dockerfile`) is also the sandbox's system: bwrap mounts its
`/usr` into every sandbox, so the toolchain there is the model's. The
runtime reads its settings from the environment:

| Variable | Meaning |
|---|---|
| `LISTEN` | address, `:8080` |
| `AGENT_KEY` | the key the server sends |
| `MODEL_BASE_URL` | the OpenAI-compatible endpoint (Bifrost) |
| `MODEL`, `MODEL_API_KEY` | the model and key for a turn that names none; empty in the stacks |
| `S3_ENDPOINT`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `S3_SECURE` | Garage, `garage:3900` |
| `WORKSPACE_BUCKET`, `WORKSPACE_CACHE`, `WORKSPACE_MAX_BYTES`, `WORKSPACE_EXPIRE_DAYS` | `agent-workspaces`, `/var/lib/agent/workspaces`, 1GB, 7 (the harness section names it) |
| `SOURCES_FILE` | the tool sources, a YAML file (see "Tool sources and secrets"); unset means none |
| `SKILLS_BUCKET`, `SKILLS_DIR`, `SKILLS_CACHE` | the skill store: a bucket on the same S3, or a local directory of bundles; unset means no skills. The cache is `/var/lib/agent/skills` |
| `SKILLS_MAX_BYTES`, `SKILLS_MAX_UNPACKED_BYTES`, `SKILLS_MAX_ENTRIES`, `SKILLS_MAX_CATALOG_BYTES` | a bundle's limits, 256MB, 1GB and 10000, and the bytes of skill descriptions in the system prompt, 8KB |
| `PACKAGE_PROXY` | `host:port` of package-proxy; unset means no package installs |
| `SANDBOX_CGROUP`, `SANDBOX_MEMORY_BYTES`, `SANDBOX_PIDS`, `SANDBOX_CPUS` | per-sandbox limits; 2GB, 512, 2 |
| `SANDBOX_READ_ONLY` | more host paths for the sandbox, `:`-separated |
| `MAX_TURNS`, `TURN_MAX_DEADLINE` | 16, `30m` |

CI (`.github/workflows/build.yml`) pushes `ghcr.io/den-agent/harness`
(`:main`, `:sha-<commit>`). A tag `vX.Y.Z` on a commit main built tags
that image `:X.Y.Z`, without a rebuild. ShopNexus treats den as an image
from outside: dev follows `:main` (Argo CD Image Updater), prod pins a den
release in the umbrella's `values-prod.yaml`, by hand; the umbrella's
release leaves it alone.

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

**Settings.** Every limit is a field of the library's config (`skills.Store`,
`runtime.Config`, `workspace.Limits`), 0 meaning its default; `cmd/agent`
fills them from the environment. None comes with a turn: a limit is the
operator's, and a caller that could send one could lift it.

## Status

Built and tested (`go test -race ./...`, the eval, the image end to end
with an S3 store and a real model, and the compose dev stack: a turn through
Bifrost that installed an npm package through package-proxy, then a
second turn on a recreated container; and the dev cluster: a turn that
installed npm and PyPI packages through package-proxy):

- the loop with the `Stop` values above, the loop check, redaction, and
  saving long output; `ToolError`, the step limit, the final-step note, the
  omission of old results and the refusal of large results are gone
- `Message.Context`, the append-only view and its golden file
- the sandbox: bash with state between calls, write, edit, timeouts,
  background processes, loopback forwards, close, cgroup limits
- the workspace store against Garage (2026-11-28): local cache by ETag,
  download on another pod, expiry, size cap, safe pack and unpack
- tool sources (2026-11-30): `agent-tool` under each source's name, the
  broker (input and output checked, the token added outside the sandbox),
  `tools.HTTP` with a catalog against the server's real one (every schema
  compiles) or an OpenAPI 3 document, the sources file, the `<tools>`
  section
- skills (2026-11-30): the store (S3 and a directory, hash checked, cached
  per digest, unpacking capped), the frontmatter checks, the mount at `/skills`, the
  `<skills>` catalog with its cap, `den-requires`; the eval scenarios
  `skill_read_when_fits` and `skill_left_when_not`
- the runtime: the API, SSE, the lock, slots, the deadline, egress to the package proxy
  (npm, PyPI and Go installs tested), the model and key per turn, the
  harness section
- the compose services, the chart templates (helm unittest), the
  workspaces bucket job
- the eval: the schema and error scenarios through the loop, and three
  sandbox scenarios through the runtime (saved output searched, a failure
  seen through a pipe, a background server), the edit scenarios in two
  arms. Decisions measured with it and every run's numbers:
  [docs/runs.md](docs/runs.md); the latest check of the whole suite is the
  last `D-suite` run there

Not built yet:

- prod (`agent.enabled` is on in dev only)
- everything in "Server-side work"
- skill dependency environments ("Skills"), and a skills bucket in the stacks
- an MCP source, secret placeholders and the egress proxy ("Tool sources and secrets")

## Open questions

- Compaction, for when `context_full` becomes common. Left for later.
