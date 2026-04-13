# pod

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
                                               ├─ SkyPilot
                                               ├─ SSH-only
                                               ├─ Mock
                                               ├─ Daytona
                                               └─ E2B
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

Candidates (no design changes needed): Codespaces, Gitpod,
Lambda Cloud, Fly Machines.

## Quick start

```bash
pod create --provider runpod --gpus H100:2
pod model serve Qwen2.5-Coder-32B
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

Design phase. 9 tracks, 94 tasks planned.

| Track | Scope |
|-------|-------|
| pod-domain | Service interface, types, state machine, adapters |
| pod-cli | kit/cli commands consuming PodService |
| ssh-remote | SSH sessions, dotfiles, tmux, auto port-forward |
| sync-forward | File sync (push/pull/watch), port forwarding |
| model-serve | vLLM deploy, model registry, hardware validation |
| launch-tools | IDE + agent tool attach, model resolution |
| config-naming | Config management, naming dictionaries |
| top-monitoring | Live GPU/CPU/memory utilization |
| adapters | Daytona + E2B adapters |

See [CLI design](docs/plans/2026-04-13-cli-design/design.md).

## Part of hop.top

Pod is a member of the [hop.top](https://hop.top) family. Built
on kit/domain, kit/cli, kit/config, kit/log, kit/bus. Interop
with wsm, tlc, uhp, usp, asm, eva.
