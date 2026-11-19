# pod — CLI reference

Last updated: 2026-05-05

This page enumerates every `pod` subcommand and its flags. For
narrative usage start with [getting-started.md](../getting-started.md);
for policy authoring see [policies.md](policies.md).

## Conventions

- `[name]` — optional positional. Without it, state-changing
  commands operate on the **active pod** (set via `pod use`).
- `<name>` — required positional.
- Aliases listed in italics next to the canonical verb.

## State-changing subcommands

These commands publish `kit.runtime.entity.pre_persisted` and are
subject to policy enforcement. All accept `--note|-n` for the audit
trail.

### `pod create [name]`  *(new, add)*

Provision a new pod via the configured provider.

| Flag | Short | Default | Notes |
|------|-------|---------|-------|
| `--file` | `-f` | — | Path to a `pod.yaml` spec file |
| `--name` | | — | Pod name (overrides spec file) |
| `--provider` | | (registry default) | See the provider list below |
| `--image` | | — | Container image |
| `--cpu` | | 0 | Number of vCPUs |
| `--ram` | | 0 | RAM in GB |
| `--disk` | | 0 | Disk size in GB |
| `--gpu` | | — | GPU type (e.g. `A100`, `H100`) |
| `--gpu-count` | | 0 | Number of GPUs |
| `--region` | | — | Region (provider-specific). Triggers `cross-region-launch-requires-note` when set |
| `--tag` | | — | Repeatable. `--tag prod --tag training`. Visible to policy CEL via `resource.fields.Spec.Tags` |
| `--dry-run` | | false | Print plan without provisioning |
| `--note` | `-n` | — | Reason note (recorded for audit; future policies may require it) |

<!-- [[[cog
import subprocess
cog.out(subprocess.check_output(
    ["go", "run", "./internal/tools/providersmd", "cli-providers"],
    text=True))
]]] -->
Providers: `aws`, `daytona`, `digitalocean`, `docker`, `e2b`, `exedev`,
`gcp`, `hetzner`, `mock`, `modal`, `runloop`, `runpod`, `skypilot`,
`sprites`, `ssh`.
<!-- [[[end]]] -->

```bash
pod create trainer-1 --provider skypilot --gpu H100 --gpu-count 8 \
  --region us-central1 --tag prod --note "release-r4 training"
```

### `pod destroy [name]`  *(rm, del)*

Tear down a pod and release its resources.

| Flag | Short | Default | Notes |
|------|-------|---------|-------|
| `--force` | | false | Skip confirmation |
| `--keep-storage` | | false | Preserve attached volumes |
| `--note` | `-n` | — | Reason note (recorded for audit; default policy `delete-requires-note` denies an empty note) |

```bash
pod destroy trainer-1 --force --note "training complete; archiving outputs separately"
```

### `pod stop [name]`  *(down, halt)*

Pause a running pod. Routes through `Service.Update` with a status
flip to `Stopped`; `LifecycleRepository.Update` dispatches the
adapter call after pre-event guards run.

| Flag | Short | Default | Notes |
|------|-------|---------|-------|
| `--note` | `-n` | — | Reason note (recorded for audit; future policies may require it) |

```bash
pod stop trainer-1 --note "patching"
```

### `pod start [name]`  *(up, resume)*

Resume a previously stopped pod. Same flow as `stop` with status
flip to `Running`.

| Flag | Short | Default | Notes |
|------|-------|---------|-------|
| `--note` | `-n` | — | Reason note (recorded for audit; future policies may require it) |

```bash
pod start trainer-1 -n "patch complete"
```

## Read-only subcommands

These commands do not publish veto-able events.

### `pod ps`  *(ls, list)*

List all known pods.

| Flag | Default | Notes |
|------|---------|-------|
| `--format` | `table` | `table`, `json`, `yaml`, `wide` |

### `pod show [name]`  *(info, inspect)*

Render full detail for a single pod.

### `pod use <name>`  *(switch, ctx)*

Set the active pod context. Subsequent commands that accept an
optional `[name]` will default to this pod.

### `pod adapter list` / `pod adapter install <adapter>`

Manage compute adapter prerequisites (binary checks, install
scripts).

## Other subcommands

### `pod launch [tool]`

Attach a development tool to a running pod. See
[../models.md](../models.md).

Agent harnesses (`claude`, `codex`, `opencode`, `aider`, `pi`) run
on the pod in a tmux session named `pod-<pod>-<tool>`; your
terminal attaches when stdin is a terminal.

| Flag | Effect |
|------|--------|
| `--pod <name>` | Pod to use (default: active pod) |
| `--runtime <name>` | Force `host`, `devvm` or `devcontainer`. Default: `launch.runtime`, else the first available of devvm, devcontainer, host |
| `--local` | Run the harness on this machine: forward the model port, set env, spawn locally |
| `--detach` | Start the session and print how to attach and view it |
| `--dry-run` | Print the plan; touch nothing |
| `--format json` | Report `pod`, `tool`, `runtime`, `session`, `reused`, `attached`, `attach`, `view`, `dry_run` |

Runtime details: [devcontainer](devcontainer.md).

The harness logs in on the pod with its own flow; pod sends no
token. A missing harness binary exits 3 with the fix; pod never
installs it. `--runtime` conflicts with `--local` (exit 2).

### `pod agent`

Open an interactive chat session with a model. See
[../models.md](../models.md).

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | General error (validation, repo, adapter) |
| 4 | Policy denial — see [policies.md](policies.md) |

## Environment variables

| Variable | Effect |
|----------|--------|
| `POD_POLICY_FILE` | Override the YAML loaded by the policy engine. Useful for tests + CI. Default: `$XDG_CONFIG_HOME/pod/policies.yaml` |
| `KIT_POLICY_ROLE` | Role string surfaced to CEL via `principal.role`. CI workflows typically set `KIT_POLICY_ROLE=cibot` |
| `XDG_CONFIG_HOME` | Standard XDG var; controls where pod looks for `policies.yaml`, `config.yaml` |
| `E2B_API_KEY` | Enables the e2b adapter at runtime |

## Topic vocabulary

| Topic | Phase | Veto-able? | Pod commands |
|-------|-------|-----------|--------------|
| `kit.runtime.entity.pre_persisted` | After validation, before adapter dispatch | Yes | `create`, `destroy`, `stop`, `start` |
| `kit.runtime.entity.pre_validated` | Before validation | Yes (kit-defined) | none today |
| `kit.runtime.state.pre_transitioned` | State machine pre-transition | Yes (kit-defined) | none today |

Policy authors target `kit.runtime.entity.pre_persisted` for every
shipped pod rule today. See [policies.md](policies.md#available-topics)
for the full list.
