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

## Architecture

Pod separates the **what** (session + model + tooling) from
the **how** (provisioning). The adapter interface is "give me
a machine I can connect to." No assumption of GPU, CLI
shell-out, or instance lifetime.

```text
CLI ──→ PodService (domain.Service[Pod]) ──→ Adapter
 │                                            ├─ SkyPilot
 │                                            ├─ SSH-only
 │                                            ├─ Mock
 │                                            ├─ Daytona
 │                                            ├─ E2B
 │                                            ├─ Docker
 │                                            ├─ DigitalOcean
 │                                            ├─ Hetzner
 │                                            ├─ GCP (gcloud)
 │                                            └─ AWS (aws-cli)
```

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

Domain layer built on `kit/domain` — generic Entity,
Repository[T], Service[T] with middleware, StateMachine with
bus hooks. Pod is the first consumer; tlc and aps follow.

## Adapters

| Adapter | Transport | Purpose | Status |
|---------|-----------|---------|--------|
| SkyPilot | CLI shell-out | Multi-cloud GPU orchestration | v1 |
| SSH-only | SSH | BYO machine | v1 |
| Mock | In-memory | Testing, CI, demos | v1 |
| Daytona | CLI shell-out | Persistent dev environments | v1 |
| E2B | Go SDK / HTTP | Ephemeral sandboxed execution | v1 |
| Docker | CLI shell-out | Local container lifecycle | v1 |
| DigitalOcean | CLI (doctl) | Droplet provisioning | v1 |
| Hetzner | CLI (hcloud) | Cloud server lifecycle | v1 |
| GCP | CLI (gcloud) | Compute Engine instances | v1 |
| AWS | CLI (aws) | EC2 instance management | v1 |

Candidates (no design changes needed): Codespaces, Gitpod,
Lambda Cloud, Fly Machines.

## Quick start

```bash
# Create a pod with specific hardware requirements
pod create my-gpu-server --provider aws --cpu 4 --ram 16 --disk 100 --gpu A100

# Serve a model
pod model serve Qwen2.5-Coder-32B

# Launch an agent tool
pod launch claude --model Qwen2.5-Coder-32B
```

## Commands

```text
pod create  ps  show  start  stop  destroy
pod use  ssh  exec  top  sync  forward
pod launch  agent
pod model {serve,ps,logs,stop}
pod config {init,get,set,list,dict}
```

## Status

Implementation complete. 9 tracks delivered.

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

See [CLI design](docs/plans/2026-04-13-cli-design/design.md), 
[Scraping Jobs](docs/guides/scraping-jobs.md), 
and [docs/](docs/) for guides.

## Part of hop.top

Pod is a member of the [hop.top](https://hop.top) family. Built
on kit/domain, kit/cli, kit/config, kit/log, kit/bus. Interop
with wsm, tlc, uhp, usp, asm, eva.
