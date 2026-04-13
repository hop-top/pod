# pod

SSH-native GPU pod manager. Wraps SkyPilot for provisioning and
vLLM for model serving into a single developer-centric CLI.

```text
pod create → pod model serve qwen-32b → pod launch claude
```

Three commands from nothing to coding with your own model on
your own hardware.

## What pod does

- **Provisions** GPU pods on any cloud (RunPod, Lambda, AWS, GCP)
- **Deploys** models with best-tested defaults via vLLM
- **Connects** your tools (Claude Code, Cursor, Codex) to pods
- **Manages** SSH sessions with dotfiles, tmux, port-forwarding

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

Draft — design phase. See [CLI design](docs/plans/2026-04-13-cli-design/design.md)
for full spec.

## Part of hop.top

Pod is a member of the [hop.top](https://hop.top) family. Built
with kit/cli, kit/config, kit/log, and interoperates with wsm,
tlc, uhp, usp, asm, and eva.
