# Deploying den

How to run den: the image, its settings, and what bubblewrap needs from a
container or a Kubernetes pod. The design is in
[ARCHITECTURE.md](../ARCHITECTURE.md).

## The image and its settings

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
| `TOOL_CALL_TIMEOUT` | how long the caller has to answer a call to one of the turn's tools, `2m`; the model then reads that it timed out |
| `SKILLS_CACHE` | where skill bundles are kept unpacked, `/var/lib/agent/skills`. A bundle comes from the skill's URL in the turn, or the caller uploads it (`POST /invocations`, `application/zstd`) when a turn is refused as `missing_skills`. A new pod starts empty; what a killed upload left is removed at startup |
| `SKILLS_ORIGINS` | where the runtime may fetch a skill's URL from, scheme and host with an optional port, separated by commas or spaces (`https://skills.s3.us-east-1.amazonaws.com`); unset means a turn whose skill has a URL is refused as `bad_request`, and bundles come only by upload |
| `SKILLS_CACHE_MAX_BYTES` | how much the unpacked bundles may take together, 2GB. Past it, the bundles used longest ago go, never the new one; a running turn loses a skill only if the skills in use at once take more than this. Each removal logs `skill evicted`; frequent ones mean the cap is too small for the skills in use. On AgentCore Runtime, whose session storage holds 1GB, set it to about 600MB, and `SKILLS_MAX_UNPACKED_BYTES` to 300MB. `SKILLS_MAX_UNPACKED_BYTES` must be at most half of it (the runtime will not start otherwise), and the volume under `SKILLS_CACHE` needs room beyond it for one bundle as sent and one as unpacked |
| `SKILLS_MAX_BYTES`, `SKILLS_MAX_UNPACKED_BYTES`, `SKILLS_MAX_ENTRIES`, `SKILLS_MAX_CATALOG_BYTES` | a bundle's limits, 256MB, 1GB and 10000, and the bytes the skills' catalog may take in the system prompt, 8KB (a turn over it is refused as `bad_request`) |
| `PACKAGE_PROXY` | `host:port` of package-proxy; unset means no package installs |
| `SANDBOX_CGROUP`, `SANDBOX_MEMORY_BYTES`, `SANDBOX_PIDS`, `SANDBOX_CPUS` | per-sandbox limits; 2GB, 512, 2 |
| `SANDBOX_READ_ONLY` | more host paths for the sandbox, `:`-separated |
| `MAX_TURNS`, `TURN_MAX_DEADLINE` | 16, `30m` |
| `SHUTDOWN_WAIT` | how long a stopping runtime waits for running turns before it pauses them, `2m`. The pod's grace period must cover it, a tool call's timeout and a workspace save |

CI (`.github/workflows/build.yml`) pushes `ghcr.io/den-agent/harness`
(`:main`, `:sha-<commit>`). A tag `vX.Y.Z` on a commit main built tags
that image `:X.Y.Z`, without a rebuild. ShopNexus treats den as an image
from outside: dev follows `:main` (Argo CD Image Updater), prod pins a den
release in the umbrella's `values-prod.yaml`, by hand; the umbrella's
release leaves it alone.

**Settings.** Every limit is a field of the library's config (`skills.Store`,
`server.Config`, `workspace.Limits`), 0 meaning its default; `cmd/agent`
fills them from the environment. None comes with a turn: a limit is the
operator's, and a caller that could send one could lift it.

## In a container and in Kubernetes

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
