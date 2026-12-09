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
| `--supervisor` | | false | Opt in to the [session supervisor](supervisor.md#control) lifecycle (`supervisor: true` in a spec file). Start, stop and destroy then manage it |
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
`gcp`, `hetzner`, `mock`, `modal`, `openshell`, `runloop`, `runpod`,
`skypilot`, `sprites`, `ssh`.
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

On a pod created with `--supervisor`, destroy first releases the
supervisor's bridge helper, registry entry and token files (also when
the pod host is unreachable, so no registry entry outlives the pod).
Volumes follow the existing destroy semantics: destroy does not
delete them itself.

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

On a pod created with `--supervisor`, the supervisor is brought down
first, while the pod host is still reachable. A failure is reported as
a warning and does not block the stop.

### `pod start [name]`  *(up, resume)*

Resume a previously stopped pod. Same flow as `stop` with status
flip to `Running`.

| Flag | Short | Default | Notes |
|------|-------|---------|-------|
| `--note` | `-n` | — | Reason note (recorded for audit; future policies may require it) |
| `--recreate` | | false | Supervisor pods only: remove the stopped supervisor container first so it is created again on the configured image (volumes kept; refused while it runs, exit 4). On a pod without `--supervisor`: usage error, exit 2 |

```bash
pod start trainer-1 -n "patch complete"
pod start trainer-1 --recreate   # roll the supervisor onto a new image
```

On a pod created with `--supervisor`, the supervisor is brought up
after the adapter start (same path as `pod supervisor up`). If it does
not come up the command exits 1, names the failure and the retry
(`pod supervisor up <pod>`); the pod stays running.

## Read-only subcommands

These commands do not publish veto-able events.

### `pod ps`  *(ls, list)*

List all known pods.

| Flag | Default | Notes |
|------|---------|-------|
| `--format` | `table` | `table`, `json`, `yaml`, `wide` |

### `pod show [name]`  *(info, inspect)*

Render full detail for a single pod. A pod created with
`--supervisor` also reports a `supervisor` block (`enabled`,
`running`, `outdated`; `error` when the pod host cannot be reached).
Pods without the field render exactly as before.

### `pod use <name>`  *(switch, ctx)*

Set the active pod context. Subsequent commands that accept an
optional `[name]` will default to this pod.

### `pod adapter list` / `pod adapter install <adapter>`

Manage compute adapter prerequisites (binary checks, install
scripts). `install --format json|yaml` emits
`{adapter, commands, setup}` on stdout; progress and install-command
output go to stderr.

### `pod secret set|list|rm`

Declared harness secrets in a pod's supervisor sandbox. Details and
the provisioning flow: [supervisor](supervisor.md#credentials).

| Command | Effect |
|---------|--------|
| `pod secret set <pod> <harness> <ENV> --from-aps <profile>/<KEY>` | provision from an aps profile secret |
| `pod secret set <pod> <harness> <ENV> --from-file <path>` | provision from a local 0600 file |
| `pod secret list [pod]` | declared secrets: names, source refs, sandbox paths; never values |
| `pod secret rm <pod> <harness> <ENV>` | delete the sandbox file and the declaration; gated by `--confirm` |

`set` flags: `--rotate` replaces an existing sandbox secret;
`--runtime` (default `devcontainer`); `--note|-n`. `--dry-run` on
`set` and `rm` prints the plan and reads or sends nothing. Refusals
(undeclared env for the harness, unknown harness, rotating-login
source, both or neither source) exit 2.

### `pod supervisor up|down|status`

Manual control of a pod's session supervisor (hsd), for any pod,
independent of `--supervisor`. Without a pod argument the active pod
is used. Details: [supervisor](supervisor.md#control).

| Command | Tier | Effect |
|---------|------|--------|
| `pod supervisor up [pod]` | write | prepare homes, start or reuse the sandbox, wait for ready, provision declared secrets, mint a token, bridge the socket, publish the registry entry; safe to repeat |
| `pod supervisor down [pod]` | destructive | stop the sandbox (ends live sessions), release the bridge, token and registry entry; gated by `--confirm` (non-TTY refuses without `--confirm=yes`) |
| `pod supervisor status [pod]` | read | state, image against the configured image (`outdated`), endpoint, registry entry, declared secrets count |

Flags: `--runtime` (default `devcontainer`; `devvm` needs hsd installed in the VM, see
[devvm](devvm.md); `host` and unknown runtimes exit 2); `--note|-n` on `up`
and `down`; `--recreate` on `up` removes the stopped supervisor
container (never a volume) so it is created again on the configured
image: a running supervisor is refused (exit 4, stop it with `down`
first), `devvm` exits 2; without it an existing container is reused
whatever its image and an outdated one earns a one-line note on stderr
(silenced by `--quiet` or `--no-hints`); `--dry-run` on `up` and
`down` prints the plan and touches nothing (with `--recreate`: the
container, current and configured image ids, volumes kept). `status --format json` reports `pod`, `runtime`,
`instance`, `enabled`, `exists`, `running`, `image`,
`configured_image`, `outdated` (`null` when either image is unknown),
`endpoint`, `registry`, `bridge_pid`, `secrets_declared`. No token
or secret value is ever printed.

## Other subcommands

### `pod exec [name] -- <command...>`

Run a single non-interactive command on a running pod via its adapter
connector. Without a pod name before `--`, targets the active pod.

| Flag | Default | Notes |
|------|---------|-------|
| `--cwd` | — | Working directory on the pod |
| `--env` | — | Repeatable `KEY=VALUE` (overrides `--env-file`; later wins) |
| `--env-file` | — | Repeatable path to a `KEY=VALUE` file (`#` comments, blank lines, optional `export ` prefix) |
| `--format` | `text` | `json` or `yaml` emits `{pod, command, stdout, stderr, exit_code}` |

Env keys must match `^[A-Za-z_][A-Za-z0-9_]*$` (exit 2 on malformed
entries). In default text format, remote stdout and stderr stream
directly to stdout and stderr. Non-zero remote exit codes propagate in
every format.

```bash
pod exec trainer-1 --cwd /workspace --env MODE=eval -- python eval.py
pod exec --env-file .env -- uname -a
pod exec --format json trainer-1 -- hostname
```

### `pod cp <src> <dst>`

Copy a file or directory between the local machine and a running pod
using `<pod>:<path>` syntax. Exactly one of `<src>` or `<dst>` must
be remote (both local or both remote exit 2; stopped pod exits 4).

| Flag | Default | Notes |
|------|---------|-------|
| `--format` | `text` | `json` or `yaml` emits `{direction, pod, local, remote, kind}` |

Copying a local directory archives it as `.tar.gz`, uploads it to the
pod, extracts it into `<dst>`, and removes the temporary archive.

```bash
pod cp ./config.yaml trainer-1:/workspace/config.yaml
pod cp ./src trainer-1:/workspace/src
pod cp trainer-1:/workspace/metrics.json ./metrics.json
```

### `pod upload <name> <local-path> <remote-path>`

Upload one local file to a running pod. Silent on success;
`--format json|yaml` emits `{pod, local, remote, uploaded}`.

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
| `--format json` | Report `pod`, `tool`, `runtime`, `session`, `reused`, `attached`, `attach`, `view`, `dry_run`; a `--dry-run` plan adds `steps`, plus `type`, `model`, `extra_args` where they apply |

With no tool, `pod launch --format json|yaml` lists the tools as
`[{name, binary, type}]`.

Runtime details: [devcontainer](devcontainer.md).

The harness logs in on the pod with its own flow; pod sends no
token. A missing harness binary exits 3 with the fix; pod never
installs it. `--runtime` conflicts with `--local` (exit 2).

#### `devvm` runtime

Runs the harness in a [devvm](https://devvm.dev) VM (one VM per
project folder) on the pod host, inside a tmux session in the VM.
Preferred in auto selection: `devvm`, then `devcontainer`, then
`host`.

- **Requirements, on the pod host.** `devvm`, `ssh`, and a
  virtualization backend: macOS (Apple Virtualization), or Linux
  with `/dev/kvm` readable and writable. Most cloud VMs lack nested
  virtualization; there the probe reports why and auto falls
  through.
- **Harnesses.** `claude`, `codex`, `opencode` (what devvm 0.1.0
  installs). Others (`pi`, `aider`) are unsupported: auto skips
  devvm for them, and `--runtime devvm` fails with the reason.
- **Project folder.** `~/.pod/devvm/<pod>` on the pod host, created
  on first use. Pod runs `devvm host --here --no-input` there
  (headless: readies and starts the VM, writes the ssh config).
  The VM must already exist: `devvm host` never creates one. Create
  it headless on the pod host: `devvm --here --no-input --agents
  <tool>` in that folder (minutes the first time).
- **Reaching the VM.** From the pod host, `ssh -F
  $XDG_DATA_HOME/devvm/ssh_config <alias>` (default
  `~/.local/share/devvm/ssh_config`). The alias is parsed from the
  "Connect with ssh <host>" line of `devvm host`; if that cannot be
  parsed it falls back to `devvm-<folder>` by devvm's slug rules.
  Pod always passes `-F` and never edits the pod's `~/.ssh/config`.
- **Credentials.** Pod moves none. devvm keeps harness logins on the
  pod host (`devvm agent login <tool>`); the VM holds placeholders
  that devvm's host proxy replaces. Network tiers are devvm's.
- **Stop.** Ends the tmux session only. The VM stays up: it holds
  per-folder state other sessions may use, and stopping or removing
  it (`devvm stop`, `devvm rm`) is the operator's call.
- **Status.** Pinned to devvm 0.1.0 and checked live on macOS
  (Apple Virtualization); Linux/KVM and a real harness login are not
  checked. Requirements, vetting, what was verified and what was not:
  [devvm](devvm.md).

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
