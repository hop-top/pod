# pod

[![12fc](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/hop-top/pod/main/.12fc.json)](https://github.com/hop-top/pod/actions/workflows/12fcc.yaml)

Session, model, and tooling layer on top of any remote compute.

```text
pod create → pod model serve qwen-32b → pod launch claude
```

Three commands from nothing to coding with your own model on
your own hardware.

## What pod does

- **Provisions** remote compute via pluggable adapters
- **Deploys** models with best-tested defaults via vLLM
- **Connects** your tools (Claude Code, Cursor, Codex) to pods
- **Manages** SSH sessions with dotfiles, tmux, port-forwarding
- **Shows** what an agent is doing, view-only, over the same SSH
  connection

## Architecture

Pod separates the **what** (session + model + tooling) from
the **how** (provisioning). The adapter interface is "give me
a machine I can connect to." No assumption of GPU, CLI
shell-out, or instance lifetime.

<!-- [[[cog
import subprocess
cog.out(subprocess.check_output(
    ["go", "run", "./internal/tools/providersmd", "diagram"],
    text=True))
]]] -->
```text
CLI ──→ PodService (domain.Service[Pod]) ──→ Adapter
 │                                            ├─ AWS (aws-cli)
 │                                            ├─ Daytona
 │                                            ├─ DigitalOcean
 │                                            ├─ Docker
 │                                            ├─ E2B
 │                                            ├─ exe.dev
 │                                            ├─ GCP (gcloud)
 │                                            ├─ Hetzner
 │                                            ├─ Mock
 │                                            ├─ Modal
 │                                            ├─ OpenShell
 │                                            ├─ Runloop
 │                                            ├─ Runpod
 │                                            ├─ SkyPilot
 │                                            ├─ Sprites
 │                                            └─ SSH-only
```
<!-- [[[end]]] -->

```text
 ├─ ssh/         client, config, dotfiles, tmux, ports
 │   └─ sshtest/ exported test fakes
 ├─ sync/        file push/pull/watch
 ├─ forward/     port forwarding + auto-detect
 ├─ model/       vLLM model management
 ├─ top/         live resource monitoring
 ├─ config/      kit/config wrapper
 ├─ naming/      dict + format token system
 ├─ spec/        YAML spec loader
 └─ domain/      pod types, state machine
```

## Adapters

<!-- [[[cog
import subprocess
cog.out(subprocess.check_output(
    ["go", "run", "./internal/tools/providersmd", "table"],
    text=True))
]]] -->
| Adapter | Transport | Purpose | Status |
|---------|-----------|---------|--------|
| AWS | CLI ([aws](https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html)) | EC2 instance management | v1 |
| Daytona | CLI ([daytona](https://www.daytona.io/docs/tools/cli/)) | Persistent dev environments | v1 |
| DigitalOcean | CLI ([doctl](https://docs.digitalocean.com/reference/doctl/how-to/install/)) | Droplet provisioning | v1 |
| Docker | CLI ([docker](https://docs.docker.com/get-docker/)) | Local container lifecycle | v1 |
| E2B | Go SDK / HTTP | Ephemeral sandboxed execution | v1 |
| exe.dev | HTTP + SSH | Persistent agent VMs | v1 |
| GCP | CLI ([gcloud](https://cloud.google.com/sdk/docs/install)) | Compute Engine instances | v1 |
| Hetzner | CLI ([hcloud](https://github.com/hetznercloud/cli#installation)) | Cloud server lifecycle | v1 |
| Mock | In-memory | Testing, CI, demos | v1 |
| Modal | Go SDK (gRPC) | Serverless sandboxes | v1 |
| OpenShell | CLI ([openshell](https://docs.nvidia.com/openshell/latest/about/installation)) | Policy-enforced agent sandboxes | v1 |
| Runloop | HTTP API | Suspendable devboxes | v1 |
| Runpod | HTTP API | GPU cloud pods | v1 |
| SkyPilot | CLI ([sky](https://docs.skypilot.co/en/latest/getting-started/installation.html)) | Multi-cloud GPU orchestration | v1 |
| Sprites | REST + Go SDK | Fly.io-backed agent sandboxes | v1 |
| SSH-only | SSH | BYO machine | v1 |
<!-- [[[end]]] -->

Candidates (no design changes needed): Codespaces, Gitpod,
Lambda Cloud, Fly Machines.

## Quick start

```bash
# Create a pod with specific hardware requirements
pod create my-gpu-server --provider aws --cpu 4 --ram 16 --disk 100 --gpu A100

# Serve a model
pod model serve Qwen2.5-Coder-32B

# Run an agent on the pod (log in once on the pod, with the agent's own flow)
pod launch claude

# Run it on this machine against the pod's model instead
pod launch claude --local --model Qwen2.5-Coder-32B
```

`pod launch claude|codex|opencode|aider|pi` starts the agent in a
tmux session on the pod and attaches your terminal. Re-run to
reattach; `--detach` prints the attach and view commands. Pod never
carries tokens: the agent logs in on the pod. The agent binary must
already be on the pod; a missing one is an error with the fix.
`--runtime host|devvm|devcontainer` picks where on the pod it runs;
the default is the best available.

## Watching an agent work

A pod created with `--computer-use` carries a virtual display
that processes running on the pod can draw on, and that you watch
read-only from your browser. The display stack follows the pod's
own lifecycle — `pod start` brings it up, `pod stop` takes it
down — so there is no new verb to learn, and no public port: the
view rides the managed SSH connection.

```bash
# Create a pod that carries a display
pod create my-rig --gpu H100 --computer-use

# Start the pod; the display stack comes up with it
pod start my-rig

# See the capability and the local view URL, opening nothing
pod show my-rig

# Open the view in a browser, view-only
pod launch viewer

# Or print the URL and open it yourself
pod launch viewer --no-open

# No GUI stack? Watch the agent's tmux session read-only
pod launch viewer --terminal
```

`viewer` is a `pod launch` tool alongside `claude`, `cursor`, and
the rest — deliberately not a verb of its own (see
[ADR-014](docs/adr/adr-014-screenshare-view-only.md)). Set
`computer-use.port` to pin the local port the view is forwarded
to; see [configuration](docs/configuration.md) for the other
`computer-use.*` keys.

`DISPLAY` names an X server on the pod, so only pod-side
processes can draw on it. `pod launch claude` runs the agent on
the pod. `pod launch claude --local` spawns it on *your* machine,
so it cannot draw there — it prints that limitation rather than
exporting a `DISPLAY` that would point at your own screen.

For the full path end to end — building the showcase image, the pod
lifecycle, what view-only means, and the honest limits — see the
[computer-use showcase guide](docs/guides/computer-use-showcase.md).

An idle view is torn down after `computer-use.idle-timeout`. Pod
runs no daemon, so the sweep happens on the next `pod start`
rather than on a timer; set the timeout to `0` to disable it.

## Commands

```text
pod create  ps  show  start  stop  destroy
pod use  ssh  exec  top  sync  forward
pod launch  agent
pod model {serve,ps,logs,stop}
pod config {init,get,set,list,dict}
```

## Status

Implementation complete. 10 tracks delivered.

| Track | Scope | Status |
|-------|-------|--------|
| pod-domain | Service interface, types, state machine, adapters | done |
| pod-cli | kit/cli commands consuming PodService | done |
| ssh-remote | SSH sessions, dotfiles, tmux, auto port-forward | done |
| sync-forward | File sync (push/pull/watch), port forwarding | done |
| model-serve | vLLM deploy, model registry, hardware validation | done |
| launch-tools | IDE + agent tool attach, model resolution | done |
| config-naming | Config management, naming dictionaries | done |
| top-monitoring | Live GPU/CPU/memory utilization | done |
| adapters | Daytona + E2B adapters | done |
| computer-use | Virtual display, view-only GUI + terminal viewer | done |

See [CLI design](docs/plans/2026-04-13-cli-design/design.md),
[Scraping Jobs](docs/guides/scraping-jobs.md),
[Policies](docs/pod/policies.md) /
[Policy migration](docs/pod/policy-migration.md) /
[CLI reference](docs/pod/cli-reference.md),
and [docs/](docs/) for guides.

## Part of hop.top

Pod is a member of the [hop.top](https://hop.top) family. Built
on kit/domain, kit/cli, kit/config, kit/log, kit/bus. Interop
with wsm, tlc, uhp, usp, asm, eva.
