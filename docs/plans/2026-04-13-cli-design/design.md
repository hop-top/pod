# Pod CLI Design

Author: jadb
Date: 2026-04-13
Status: Draft

## Purpose

Pod is the session, model, and tooling layer on top of any
remote compute. It manages pod lifecycle — provisioning, model
deployment, monitoring, developer tooling — through pluggable
adapters.

Adapters handle provisioning (SkyPilot, Daytona, E2B,
SSH-only, etc.) but ignore session management, model
deployment, and tool integration. Pod glues these into one
workflow:

```text
pod create → pod model serve qwen-32b → pod launch claude
```

Three commands from nothing to coding with your own model on your own
hardware.

## Target Users

- Solo-first, team-ready later
- Primary: lean AI researcher, product engineer
- Secondary: infrastructure specialist, power-user developer
- See [personas](../../personas/) for full detail

## hop.top Family Membership

Pod is standalone but a member of the hop.top product family.
It MUST use hop.top packages over custom implementations and
MUST interoperate with sibling tools.

### MUST use (dependencies)

| Package | Purpose | Replaces |
|---------|---------|----------|
| `kit/cli` | CLI framework, flags, subcommands | cobra, urfave |
| `kit/log` | Structured logging | zerolog, zap |
| `kit/bus` | Event bus / messaging | custom pub/sub |
| `kit/config` | Configuration management | viper |
| `kit/upgrade` | Self-update mechanism | custom updater |
| `kit/uri` | Structured identifier parsing | custom parsers |
| `kit/hdl` | Custom URI scheme registration | custom OS hooks |
| `hop.top/xrr` | Cross-runtime recorder (cassettes) | custom mocks |
| `hop.top/ben` | Benchmarking framework | custom benchmarks |

### MUST interoperate with (siblings)

| Tool | What it does | How pod interacts |
|------|-------------|-------------------|
| `wsm` | Workspace/session manager | Emit workspace events; register pods as workspace resources |
| `tlc` | Task/track orchestration | Link pod operations to tasks; flow integration |
| `uhp` | Universal Hooks Protocol | Expose pod lifecycle hooks (pre/post create, destroy, etc.) |
| `usp` | Universal Sessions Protocol | Daemon on pod; enables cross-tool session resume |
| `asm` | Agnostic session manager | Register pod SSH/model sessions for cross-tool tracking |
| `eva` | Enforcement/validation | Validate pod configs and model deploy against contracts |

Additional conventions TBD as design matures. Pod must remain
a well-behaved family member: use shared infrastructure,
follow shared patterns, avoid duplicating what kit provides.

## Adapter Ecosystem

v1 adapters (built-in):

| Adapter | Transport | Purpose |
|---------|-----------|---------|
| SkyPilot | CLI shell-out | Multi-cloud GPU orchestration |
| SSH-only | SSH | BYO machine; pod manages session/model layer |
| Mock | In-memory | Testing, CI, demos |
| Daytona | CLI shell-out | Persistent dev environments (self-hosted/cloud) |
| E2B | Go SDK / HTTP | Ephemeral sandboxed execution |

Potential candidates (no design changes needed):

| Adapter | Transport | Notes |
|---------|-----------|-------|
| Codespaces | `gh` CLI | Repo-bound; no GPU |
| Gitpod | API | Repo-bound; limited GPU |
| Lambda Cloud | HTTP API | Direct GPU cloud; SkyPilot alternative |
| Fly Machines | `fly` CLI | GPU Machines (A100); ephemeral-leaning |

Adapter interface contract: Create, Destroy, Start, Stop, List,
Get. No assumption of CLI shell-out, GPU presence, or long-lived
instances. Provider-specific config flows through
PodSpec.Overrides.

## Design Principles

1. **Pod is the noun.** Not cluster, not instance. Users think in pods.
2. **SSH-native.** Dotfile sync, persistent sessions, auto
   port-forwarding, SSH config management — built in.
3. **Hybrid wrapper.** Thin where SkyPilot works. Opinionated
   on SSH sessions, model deploy, and tool integration.
4. **Flags for quick, YAML for complex.** CLI flags handle
   common cases; `pod.yaml` handles reproducible setups.
   Flags override YAML.
5. **Infer when unambiguous.** Active pod, sole running model,
   single provider — resolve automatically. Error with
   guidance when ambiguous.
6. **Adapter-agnostic.** Pod's value is the session + model +
   tooling layer on top of any remote compute. The adapter
   interface is "give me a machine I can connect to." Adapters
   must not leak provider-specific concepts through the
   interface.

### D1: `pod model` stays top-level

Model serving stays as `pod model serve`, not restructured
under a `pod gpu` group. Reasoning: `model` is a domain
concept (deploy a model), not a hardware concept (use a GPU).
Non-GPU pods simply don't support model commands — same
pattern as `pod top --gpus-only` on pods without GPUs.
Hardware gating is per-command, not per-command-group.

## Command Tree

See [command-tree-v1.mmd](command-tree-v1.mmd) for visual diagram.

### Top-Level Commands

| Command | Purpose | Aliases | Short |
|---------|---------|---------|-------|
| `create [name]` | Provision new pod | new, add | - |
| `destroy <name\|id>` | Tear down pod + resources | remove, rm, del, delete | - |
| `ps` | List pods | list, ls | - |
| `show <name\|id>` | Detailed pod info + resource spec | info, inspect | - |
| `start <name\|id>` | Resume stopped pod | up, resume | - |
| `stop <name\|id>` | Stop pod (preserve state) | down, halt | - |
| `use [name\|id]` | Switch/show active pod context | switch, ctx | - |
| `ssh <name\|id>` | Interactive shell | shell, connect | - |
| `exec <name\|id> <cmd...>` | One-off remote command | run | - |
| `top <name\|id>` | Live resource utilization | stats, resources | - |
| `sync <name\|id>` | File sync (push/pull/watch) | - | - |
| `forward <name\|id>` | Port forwarding | fwd, tunnel | - |
| `launch [tool]` | Attach dev tool to pod | open, ide | - |
| `agent [name\|id]` | Chat with deployed model | chat | - |

Implicit shortcut: `pod [name]` without a command opens SSH.

### pod create

```text
pod create [name]
    --provider <p>                   runpod, lambda, aws, gcp, etc.
    --gpus <type:count>              e.g. A100:2, H100:4
    --image <img>                    base image
    --storage <mount>                NFS/network storage
    --env-sync                       push local env vars to remote
    --vllm-build <release|nightly|gpt-oss>
    --dict <name|path|url>           name dictionary
    --fmt <format>                   name format string
    -f, --file <pod.yaml>            spec file
    --dry-run                        show what would happen
```

Pod detects the GPU's CUDA version and installs the matching
toolkit and vLLM binaries automatically.

### pod destroy

```text
pod destroy <name|id>
    --force                          skip confirmation
    --keep-storage                   preserve network mounts
```

### pod ps

```text
pod ps
    --all, -a                        include stopped
    --format <table|json|wide>
    --provider <p>                   filter by provider
```

### pod show

```text
pod show <name|id>
    --resources, -r                  resource-only view
    --format <table|json|yaml>
```

Fixed attributes: GPU count, type, memory, provider, image,
uptime, cost. (Use `pod top` for live utilization.)

### pod top

```text
pod top <name|id>
    --watch, -w                      continuous refresh
    --gpus-only                      nvidia-smi focused view
```

Live utilization: GPU%, VRAM, CPU, memory, disk, network.

### pod ssh / exec

```text
pod ssh <name|id>
    --port, -p                       custom SSH port
    --identity, -i                   key override

pod exec <name|id> <cmd...>
    --tty, -t                        force TTY allocation
```

SSH features (all built-in, configurable via `pod config`):

- Auto port-forwarding of common ports (Jupyter, TensorBoard, etc.)
- Dotfile sync on connect
- Persistent sessions via tmux auto-attach
- SSH config auto-management (`~/.ssh/config` entries)
- VS Code Remote integration via `pod launch`
- Bidirectional file sync

### pod sync

```text
pod sync <name|id> push <local> <remote>
pod sync <name|id> pull <remote> <local>
pod sync <name|id> watch <local> <remote>     # continuous
```

### pod forward

```text
pod forward <name|id> <local:remote>
    --auto                           detect common ports
    --list                           show active forwards
```

### pod launch

Attaches a development tool to a pod. See
[launch-flow-v1.mmd](launch-flow-v1.mmd) for flow diagram.

```text
pod launch [tool]
    --model <name>                   select model (resolves pod)
    --pod <name>                     explicit pod (disambiguate)
    --dry-run                        print env/config, don't spawn
    -- <tool-args...>                pass-through to tool
```

**Tool types:**

| Type | Tools | Behavior |
|------|-------|----------|
| remote-ide | vscode, cursor, jetbrains, zed | SSH config + remote server + launch |
| local-agent | claude, codex, opencode, aider | Port forward + env vars + spawn |

Default tool: `pod config set launch.tool claude`

Resolution order for `--model` without `--pod`:

1. Scan all pods for matching model name
2. If found on exactly one pod, use it
3. If found on multiple, error with pod list

### pod model

```text
pod model serve <model-id>           # deploy on active pod
    --memory <pct>                   GPU memory limit
    --context <size>                 context window (e.g. 128k)
    --gpus <n>                       GPU count
    --wait / --no-wait               stream logs til ready (default: on)
    -- <raw-vllm-args>               pass-through to vLLM

pod model ps                         # running models + health check
pod model logs <model>               # stream logs
    --follow, -f
pod model stop [model]               # omit = stop all
    --all, -a
```

| Alias | Short |
|-------|-------|
| model deploy, model run | m serve |
| model list, model ls | m ps |
| model log | m logs |
| model kill, model down | m stop |

Known model IDs auto-apply best-tested vLLM arguments
(hermes parser, tool-calling flags). Pod blocks deployment
when the pod lacks sufficient GPUs or the required GPU type.

On startup, pod streams logs until the model reports "Ready,"
then prints the connection URL, API key, and curl/Python
snippets.

### pod config

```text
pod config init
pod config get <key>
pod config set <key> <value>
pod config list
```

| Alias | Short |
|-------|-------|
| config ls | cfg ls |
| config setup | cfg init |

Backed by [hop.top/kit/config](https://hop.top/kit/config).

Key config paths:

| Key | Purpose | Default |
|-----|---------|---------|
| `pod.name.dict` | Name dictionary | docker |
| `pod.name.fmt` | Name format string | `%name%` |
| `launch.tool` | Default launch tool | - |
| `vllm.build` | Default vLLM build | release |
| `env.sync` | Auto env-var sync | false |
| `adapter.auto-install` | Skip adapter install prompt | false |

### pod config dict

```text
pod config dict list                 # builtin + installed
pod config dict preview <dict>       # sample words
    --count <n>
pod config dict add <url>            # install remote (https, gh:)
pod config dict remove <name>        # uninstall
```

Built-in dictionaries:

| Dict | Style | Example |
|------|-------|---------|
| docker | adjective-noun | fuzzy-tiger |
| nato | phonetic alphabet | bravo |
| pokemon | pokemon names | charmander |
| sci | scientists | kepler |
| norse | norse mythology | odin |
| celestial | astronomy | andromeda |
| elements | periodic table | helium |

### pod job (deferred)

```text
pod job submit
pod job status
pod job logs
pod job cancel
```

| Alias | Short |
|-------|-------|
| job run | j submit |
| job show | j status |
| job log | j logs |
| job kill, job abort | j cancel |

Deferred. Keeps top-level focused on interactive workflows.

## Naming System

Positional optional: `pod create [name]`. If omitted, pod
generates a name from the configured dictionary and format.

```text
pod create                                    # → fuzzy-tiger
pod create --dict nato                        # → bravo-20260413
pod create --dict nato --fmt "%name%-%provider%"  # → charlie-lambda
pod create my-ml-rig                          # → my-ml-rig (verbatim)
```

Format tokens:

| Token | Example | Source |
|-------|---------|--------|
| `%name%` | fuzzy-tiger | Dictionary |
| `%seq%` | 003 | Auto-increment per user |
| `%rand%` | a3f8 | Random 4-char hex |
| `%date%` | 20260413 | YYYYMMDD |
| `%time%` | 1432 | HHMM (24h) |
| `%ts%` | 1744531200 | Unix timestamp |
| `%user%` | jadb | Local username |
| `%host%` | macbook | Local hostname (short) |
| `%provider%` | runpod | Cloud provider |
| `%region%` | us-east-1 | Cloud region |
| `%zone%` | us-east-1a | Cloud zone |
| `%gpu%` | h100 | GPU type (lowercase) |
| `%gpus%` | h100x2 | GPU type + count |
| `%vram%` | 160 | Total VRAM in GB |
| `%ngpu%` | 2 | GPU count (number only) |
| `%image%` | ubuntu-2204 | Base image (sanitized) |
| `%build%` | nightly | vLLM build |
| `%os%` | darwin | Local OS |
| `%arch%` | arm64 | Local architecture |

Tokens resolve at create time. Unknown tokens pass through
as literals. `%name%` is the only token that requires a
dictionary; all others derive from system/cloud state.

Install remote dictionaries via URL or `gh:` shorthand.

