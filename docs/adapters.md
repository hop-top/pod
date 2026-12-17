# Adapters

Adapters are the provisioning backends that give pod a machine
to work with. The adapter interface is intentionally minimal:
"give me a machine I can SSH into."

```text
CLI --> PodService --> Adapter
                        +-- SkyPilot   (multi-cloud GPU)
                        +-- SSH-only   (BYO machine)
                        +-- Mock       (testing/demo)
                        +-- Daytona    (persistent dev envs)
                        +-- E2B        (ephemeral sandboxes)
                        +-- Runloop    (suspendable devboxes)
                        +-- Sprites    (Fly.io CPU microVMs)
                        +-- Runpod     (GPU pods)
                        +-- Modal      (per-second sandboxes)
                        +-- OpenShell  (policy-enforced sandboxes)
                        +-- exe.dev    (persistent Linux VMs)
                        +-- AWS, DigitalOcean, GCP, Hetzner (cloud VMs)
```

## Cloud VM SSH connector

AWS, DigitalOcean, GCP and Hetzner are plain cloud VMs. Each
adapter shells out to its provider CLI, and `Connect` resolves the
VM's public address with the same CLI, then returns the shared ssh
connector (`internal/adapter/sshconn`): Exec over `ssh`, files over
`scp`, `Forward` as `ssh -L`. `SSHConfig` is non-nil and
`CanForward` is true, so the supervisor seam, `pod ssh`, sync and
the terminal view work. A VM with no public address (stopped, or no
public IP assigned) makes `Connect` fail with that reason instead
of returning a connector. Create and Start return no connector on
these adapters; `Connect` is what `pod` resolves through.

Host keys are pinned per instance, trust-on-first-use. First
contact records the key in
`<state>/ssh/known_hosts/<provider>-<id>` (file 0600, directory
0700; `<state>` is pod's XDG state dir), keyed by
`HostKeyAlias=<provider>-<id>` so an address change can neither
evade nor inherit a pin. Every ssh, scp, rsync, forward and
ssh_config builder carries `StrictHostKeyChecking=accept-new`,
`UserKnownHostsFile=<that file>` and the alias, and a later key
change for the same instance is refused. `pod destroy` deletes the
file. All four use `accept-new` with no pre-seed: no provider CLI
hands over the sshd host key without extra setup. Runloop, Runpod
and exe.dev pin the same way, each in its own section below; the
legacy unverified mode (`StrictHostKeyChecking=no` with
`UserKnownHostsFile=/dev/null`) no longer exists anywhere in pod.
An `SSHConfig` without a pin (SSH-only, SkyPilot's ssh_config
alias) adds no host-key options, so ssh applies the user's own
policy.

## Placement

A spec can carry a provider-neutral `placement:` block. Every field
is optional; unset means the provider's (or the template's) default.

```yaml
placement:
  template: site-gpu        # provider-native template / profile
  template_version: $Latest # needs template
  network: subnet-0a1b2c3d  # subnet / VPC / network id
  firewalls: [sg-0123abcd]  # security groups / firewall rules
  identity_profile: pod-role # IAM profile / service account
  labels: {team: ml}        # merged with pod's own labels
  public_ip: false          # unset = provider default
  connect: host             # public (default) | private | host
  connect_host: "pod-{name}.mesh"
```

- Labels `pod:managed=true` and `pod:name=<name>` are always added
  by pod; user label keys starting with `pod:` are rejected.
- `connect: host` needs `connect_host`, a host template with the
  placeholders `{id}`, `{name}` and `{label:KEY}`. It is the way to
  reach a pod by a mesh hostname with no public IP.
- Each adapter declares the fields it supports. A field the adapter
  does not support is refused at create time with an error naming
  the adapter and the field; it is never ignored. Only the `aws`
  adapter supports placement today.

## AWS

EC2 instances through the `aws` CLI. See
[Cloud VM SSH connector](#cloud-vm-ssh-connector).

- Address: `aws ec2 describe-instances` (public IP, else public
  DNS by default; see `placement.connect`).
- Login: `ubuntu` (the Ubuntu AMIs' default).
- Override keys: `aws.ssh_user`, `aws.ssh_key` (default: ssh's own
  identities and agent), `aws.region`.

### Launch template and placement

Site policy (network, firewall, IAM, encryption, block devices, user
data) belongs in an EC2 launch template managed outside pod, for
example with OpenTofu. Point the spec's shared
[`placement:` block](#placement) at it and pod launches with
`aws ec2 run-instances --launch-template ...`.

With a launch template, pod passes only the options you set
explicitly; everything else comes from the template. Without one,
pod keeps its defaults (instance type from `cpu`/`ram`, `image`
as the AMI).

The AWS adapter supports every placement field:

| Placement field | AWS mapping |
|-----------------|-------------|
| `template`, `template_version` | `--launch-template` by name or `lt-...` id; version `$Default`, `$Latest` or a number |
| `network` | `--subnet-id` (`subnet-...`) |
| `firewalls` | `--security-group-ids` (`sg-...`) |
| `identity_profile` | `--iam-instance-profile` (`Name=` or, for `arn:...`, `Arn=`) |
| `labels` | `--tag-specifications` on the instance and its volumes |
| `public_ip` | `--associate-public-ip-address` / `--no-associate-public-ip-address`; unset passes nothing |
| `connect` | `public`: public IP, else public DNS; `private`: private IP; `host`: `connect_host` template |

AWS-only keys stay in `overrides:`: `aws.instance_type`,
`aws.image_id` (the spec's `image` also sets the AMI), `aws.key_name`,
`aws.region`, `aws.ssh_user`, `aws.ssh_key`.

For `connect: host`, `{label:KEY}` is read from the instance tag
`KEY` with one extra `aws ec2 describe-instances` call; `{id}` and
`{name}` need no AWS call.

Example, with a template created elsewhere:

```yaml
name: gpu-1
provider: aws
overrides:
  aws.region: ca-central-1
placement:
  template: site-gpu
  template_version: $Latest
  network: subnet-0a1b2c3d
  firewalls: [sg-0123abcd]
  public_ip: false
  labels:
    team: ml
  connect: host
  connect_host: "pod-{name}.mesh.internal"
```

`pod create -f pod.yaml` runs the equivalent of:

```bash
aws ec2 run-instances \
  --launch-template LaunchTemplateName=site-gpu,Version=\$Latest \
  --subnet-id subnet-0a1b2c3d --security-group-ids sg-0123abcd \
  --no-associate-public-ip-address --count 1 --output json \
  --tag-specifications '[...]' --region ca-central-1
```

Notes:

- `--subnet-id`, `--security-group-ids` and
  `--(no-)associate-public-ip-address` are folded by the `aws` CLI
  into network interface 0 of the request. A template that defines
  its own network interfaces is overridden on that interface only
  when you set these fields; leave them unset to keep the
  template's.
- The `aws` CLI help says parameters given with `--launch-template`
  overwrite the template's. The AWS pages checked do not say whether
  tag lists from the template and the request merge, so do not rely
  on template tags surviving. pod always sends its own tags and your
  `labels` in the request.
- `private` and `host` connect need a route from where `pod` runs to
  the address (VPN, mesh, bastion network).

Integration tests run the adapter and the real `aws` CLI against the
[aws-emulator](https://github.com/aws/aws-emulator) (pinned 1.0.523),
not against AWS. See [aws emulator tests](pod/aws-emulator-tests.md).

## Daytona

Persistent development environments with workspace templates.

### Setup

```bash
curl -sf https://get.daytona.io | sudo bash
daytona server start
```

### Usage

```bash
pod create --provider daytona --name dev-env
```

Daytona workspaces persist across restarts. Pod shells out
to the `daytona` CLI for provisioning and lifecycle.

### Target configuration

Configure the Daytona target (local Docker, remote SSH,
cloud) through `daytona target set` before creating pods.

### No SSH transport

The connector's `SSHConfig()` is nil and `CanForward` is false.
`daytona ssh <sandbox>` is a launcher that mints a short-lived
token and runs ssh itself: it takes exactly one argument and
rejects tunnel flags (`unknown shorthand flag: 'L'`, probed on
CLI v0.231.1), and a sandbox id is not a resolvable ssh host.
Anything that needs a tunnel -- the supervisor seam, `pod ssh`,
the terminal view -- therefore refuses up front ("this pod has no
SSH transport") instead of failing late. Exec rides
`daytona exec`.

## DigitalOcean

Droplets through `doctl`. See
[Cloud VM SSH connector](#cloud-vm-ssh-connector).

- Create: `doctl compute droplet create --wait --output json`, then
  poll `ssh true` through the pinned connector until it answers;
  `Create` returns the pod and a ready connector. A droplet that is
  not reachable within the budget (or whose create is cancelled) is
  destroyed.
- Defaults: region `nyc1`, image `ubuntu-24-04-x64`, size from
  `spec.CPU`/`spec.RAM` (smallest Basic slug that covers it, else
  `s-2vcpu-4gb`; beyond `s-8vcpu-16gb` set `do.size`).
- SSH keys: `do.ssh_keys` is required (ids or fingerprints from
  `doctl compute ssh-key list`; list or comma-separated). Without it
  `Create` refuses before calling doctl.
- Errors: doctl failures surface its message with a suggested fix
  (auth, size/image/region, droplet limit, rate limit).
- Destroy: `doctl compute droplet delete --force`, then the pinned
  host keys are forgotten. A droplet that is already gone counts as
  destroyed.
- Address: `doctl compute droplet get <id> --format PublicIPv4`.
- Login: `root` -- DigitalOcean Ubuntu images log in as root, not
  `ubuntu`.
- Override keys: `do.region`, `do.size`, `do.image`, `do.ssh_keys`,
  `do.ready_timeout` (Go duration, default `5m`), `do.ssh_user`,
  `do.ssh_key` (default: ssh's own).

## E2B

Ephemeral sandboxed execution environments via the E2B
cloud platform.

### Setup

```bash
pip install e2b
```

Get an API key at [e2b.dev](https://e2b.dev) and set it:

```bash
export E2B_API_KEY=your-key-here
```

### Usage

```bash
pod create --provider e2b --name sandbox-1
```

### Template configuration

E2B uses template IDs for base environments. Specify via
spec overrides:

```yaml
provider: e2b
name: sandbox-1
overrides:
  e2b.template: "my-template-id"
```

### Ephemeral nature

E2B sandboxes are short-lived by design. They do not persist
across `stop`/`start` cycles. Use for:

- One-off code execution
- Isolated testing
- Agent-driven tasks that need sandboxing

## exe.dev

Persistent Linux VMs on [exe.dev](https://exe.dev) -- SSH-first
and agent-native. The control plane is one HTTPS endpoint
(`POST https://exe.dev/exec`, Bearer token, the command as the
request body); the data plane is direct SSH to
`exedev@<name>.exe.xyz:22`, authenticated by the account's SSH
keys. The client is pure Go and built into pod -- nothing to
install.

### Setup

Mint a scoped API token once -- signed by the account SSH key,
limited to the commands the adapter uses:

```bash
ssh exe.dev ssh-key generate-api-key --label=pod \
  --cmds=new,ls,rm,restart,whoami --exp=never
```

Set the token it prints:

```bash
export EXE_DEV_API_KEY=exe1.your-token-here
```

The adapter is registered only when the variable is non-empty.

### Usage

```bash
pod create --provider exedev --name my-vm
```

`name`, `cpu`, `ram`, `disk`, `image`, env vars, and tags all
pass through to the create call. Unset fields are omitted so
exe.dev's own defaults apply: 2 CPUs, 8GB memory, 25GB disk,
and the `boldsoftware/exeuntu` image (Ubuntu 24.04).

### Override keys

| Key                   | Type   | Default | Description                |
|-----------------------|--------|---------|----------------------------|
| `exedev.setup_script` | string | none    | `--setup-script` on create |
| `exedev.comment`      | string | none    | `--comment` on create      |

Unknown `exedev.*` keys are rejected. Both values are bounded by
upstream limits, enforced before the call: 10KiB for
`exedev.setup_script`, 200 bytes for `exedev.comment`.

### Unsupported spec fields

Create refuses rather than silently dropping what the platform
cannot honor:

- `region` -- account-level on exe.dev; run
  `ssh exe.dev set-region` and leave region unset
- `gpu` / `gpu-count` -- exe.dev has no GPU surface
- storage mounts -- not supported

### Always-on

exe.dev has no stop verb; VMs run until destroyed. `pod stop` is
advisory (returns nil without a network call), and `pod start` is
an existence check: the VM is looked up in the account's list and
its connector returned, or not-found when absent.

`pod destroy --force` is idempotent for a VM that is already gone
upstream: the failed remove is forgiven once the listing confirms
absence. Without `--force`, a missing VM is an error.

### Names are the identity

exe.dev has no separate VM ID; the name is the identity
primitive, and pod stores `vm_name` as the pod ID. Renaming a VM
upstream breaks the linkage -- the same exposure as docker
container names.

### Host keys

Host keys are pinned per VM, trust-on-first-use (`accept-new`, no
pre-seed: the `exe.dev` control plane does not report the sshd
key). First contact records the key in
`<state>/ssh/known_hosts/exedev-<vm-name>` (0600, directory 0700)
under `HostKeyAlias=exedev-<vm-name>`; ssh, scp and `Forward` all
carry the pin, and a changed key is refused. `pod destroy`
deletes the pin once the VM is confirmed gone (including the
forced "already absent" path), so a recreated VM with the same
name starts clean. If a VM is removed outside pod and recreated
under the same name, the next connection fails with an error
naming the pin file; delete that file and retry.

## GCP

Compute Engine instances through `gcloud`. See
[Cloud VM SSH connector](#cloud-vm-ssh-connector).

- Address: `gcloud compute instances describe` (external NAT IP),
  zone resolved first, `gcp.project` honored.
- Login and key follow `gcloud compute ssh`: the local username and
  `~/.ssh/google_compute_engine`. The key must already be
  authorized on the VM (metadata or OS Login); run
  `gcloud compute ssh <vm>` once to install it.
- Override keys: `gcp.ssh_user`, `gcp.ssh_key`, `gcp.project`.
- Host key: `accept-new`. Pre-seeding from guest attributes
  (`hostkeys/`) would need `enable-guest-attributes` at create,
  which pod does not set.

## Hetzner

Cloud servers through `hcloud`. See
[Cloud VM SSH connector](#cloud-vm-ssh-connector).

- Create: `hcloud server create -o json` (waits for the server to
  start), then poll `ssh true` through the pinned connector until it
  answers; `Create` returns the pod and a ready connector. A server
  that is not reachable within the budget (or whose create is
  cancelled) is deleted.
- Defaults: location `fsn1`, image `ubuntu-24.04`, type from
  `spec.CPU`/`spec.RAM` (smallest shared `cx23`..`cx53` that covers
  it, else `cx23`; use `hetzner.type` for `cpx*`/`cax*`).
- SSH keys: `hetzner.ssh_keys` is required (names or ids from
  `hcloud ssh-key list`; list or comma-separated). Without it
  `Create` refuses before calling hcloud.
- Errors: hcloud failures surface its message with a suggested fix
  (auth, type/image/location, limit or name taken, rate limit).
- Destroy: `hcloud server delete`, then the pinned host keys are
  forgotten. A server that is already gone counts as destroyed.
- No nested virtualization: Hetzner Cloud servers cannot run KVM
  guests (provider FAQ), so they host devcontainers only. There is
  no capability field to record this yet; the KVM capability work
  owns it.
- Address: `hcloud server ip <id>` (public IPv4).
- Login: `root` -- Hetzner Ubuntu images log in as root.
- Override keys: `hetzner.location`, `hetzner.type`, `hetzner.image`,
  `hetzner.ssh_keys`, `hetzner.ready_timeout` (Go duration, default
  `5m`), `hetzner.ssh_user`, `hetzner.ssh_key` (default: ssh's own).

## Mock

In-memory adapter for testing, CI, and demos. No cloud
credentials, no real resources.

### Setup

None. Built-in.

### Usage

```bash
pod create --provider mock --gpu A100 --gpu-count 4
```

Mock creates pods instantly, assigns sequential IDs, and
responds to all lifecycle operations (start, stop, destroy).
Models can be "served" against mock pods to exercise the
full workflow without GPU hardware.

Useful for:

- CI pipelines testing pod commands
- Demos and walkthroughs
- Developing against the pod CLI locally

## Modal

Ephemeral CPU/GPU sandboxes on [modal.com](https://modal.com)
via the official Go SDK's gRPC control plane -- nothing to
install, only credentials to configure.

### Setup

```bash
pip install modal
modal token new        # writes ~/.modal.toml
```

Or set the token pair directly:

```bash
export MODAL_TOKEN_ID=ak-...
export MODAL_TOKEN_SECRET=as-...
```

The adapter is registered when either the env-var pair or
`~/.modal.toml` is present.

### Usage

```bash
pod create --provider modal --name sandbox-1
pod create --provider modal --gpu T4 --name gpu-rig
```

The default image is `debian:bookworm-slim`; `--image`
replaces it.

### Override keys

| Key                       | Type   | Default | Description               |
|---------------------------|--------|---------|---------------------------|
| `modal.app`               | string | `pod`   | Modal App to create under |
| `modal.timeout`           | string | `1h`    | Max sandbox lifetime      |
| `modal.idle_timeout`      | string | `10m`   | Idle termination window   |
| `modal.unencrypted_ports` | string | none    | Public tunnel ports, `6080,8888` |

Unknown `modal.*` keys are rejected, and both durations must be
positive -- they are what makes an orphaned sandbox
self-terminate. Modal bills per second, so the defaults are
short on purpose.

### No stop or start

Sandboxes cannot be paused or resumed. `pod stop` and
`pod start` return errors rather than pretending: a nil stop
would mark the pod stopped locally while it kept running -- and
billing -- remotely. Use `pod destroy`.

### Transport

Not SSH-capable: exec and file transfer ride the SDK, and
`SSHConfig` returns nil.

### Port forwarding is a public tunnel

Forwarding relays a loopback-bound local port onto a Modal
tunnel. The local end binds `127.0.0.1` only, but the far end
is a **public, unauthenticated internet endpoint**
(`*.modal.host`) for the sandbox's whole lifetime. The loopback
bind protects the local end only; it cannot retract the remote
exposure.

Exposure is therefore strictly opt-in. A port is tunnelled only
when listed in `modal.unencrypted_ports` at create time, and
forwarding an undeclared port fails before any local listener
opens. Whatever listens on a declared port must carry its own
authentication. A `--computer-use` spec with no declared port
is refused at create time for the same reason.

## OpenShell

Policy-enforced agent sandboxes via the `openshell` CLI
(pinned `>= v0.1.10`). Pod shells out to `openshell` for sandbox
lifecycle, command execution, file transfer, loopback port
forwarding, and proxied SSH configuration.

### Setup

Install `openshell` pinned to `v0.1.10` (or run
`pod adapter install openshell`):

```bash
curl -LsSf \
  https://raw.githubusercontent.com/ai-openshell/openshell/v0.1.10/install.sh \
  | OPENSHELL_VERSION=v0.1.10 sh
openshell status
```

The adapter is registered when `openshell` is on `PATH`.

### Usage

```bash
pod create --provider openshell --name agent-1 --cpu 2 --ram 4
```

Spec fields map directly to `openshell sandbox create --detach
--no-tty --output json`: `image` (or `openshell.from`) passes
`--from`, `cpu` passes `--cpu`, `ram` passes `--memory <N>Gi`,
`gpu-count` passes `--gpu`, and `env` passes sorted `--env`
entries. GPU model types (`--gpu <type>`) are rejected because
the CLI selects GPUs by count only.

### Override keys

| Key                          | Type            | Default | Description                                        |
|------------------------------|-----------------|---------|----------------------------------------------------|
| `openshell.cedar_policy`     | string          | none    | Path to a `.cedar` file or inline Cedar policy     |
| `openshell.providers`        | list or string  | none    | Credential provider names (disables auto-attach)   |
| `openshell.from`             | string          | image   | Container image ref or `.tar`/`.tar.gz` rootfs     |
| `openshell.template`         | string          | none    | Sandbox template name (mutually exclusive w/ inline) |
| `openshell.gateway`          | string          | default | Gateway name (`--gateway`)                         |
| `openshell.gateway_endpoint` | string          | default | Explicit gateway endpoint (`--gateway-endpoint`)   |

Unknown `openshell.*` keys are rejected. When
`openshell.cedar_policy` holds inline Cedar text, pod writes it
to a mode-`0600` temporary `.cedar` file for the create call and
deletes it immediately afterward. File paths must carry the
`.cedar` extension so `openshell --policy` parses them as Cedar
rather than YAML.

Setting `openshell.providers` passes `--no-auto-providers`
followed by one `--provider` flag per name.

`openshell.template` cannot be combined with inline workload
fields (`image`, `openshell.from`, `cpu`, `ram`, `gpu`, or
`env`).

### Workspace RPC exclusion

Workspace overrides (`openshell.workspace*`) are rejected and
OpenShell workspace RPCs are not exposed. Workspace authority is
managed outside the OpenShell adapter.

### Transport, port forwarding, and SSH host keys

- `Exec` runs `openshell sandbox exec -n <sandbox> --no-tty
  --no-login-shell -- sh -c <cmd>`.
- `Upload` and `Download` run `openshell sandbox upload
  --no-git-ignore` and `openshell sandbox download`.
- `Forward` runs `openshell forward service <sandbox>
  --target-port <remote> --local 127.0.0.1:<local>` so every
  local listener binds loopback only (`CanForward() == true`).
- `SSHConfig` parses `Host`, `User` (default `sandbox`), and
  `ProxyCommand` (`openshell ssh-proxy ...`) from
  `openshell sandbox ssh-config <sandbox>`, discarding
  OpenShell's `StrictHostKeyChecking no` and
  `UserKnownHostsFile /dev/null`. Host keys are pinned per
  sandbox (`accept-new`) in
  `<state>/ssh/known_hosts/openshell-<sandbox>` (0600) under
  `HostKeyAlias=openshell-<sandbox>`. `pod destroy` deletes the
  pin once `openshell sandbox delete` succeeds. SSH resolution
  is best-effort so exec, file transfer, and forwarding keep
  working even if `sandbox ssh-config` is unavailable.

## Runloop

Devboxes with real suspend/resume, via Runloop's REST API. The
client is pure Go and built into pod -- nothing to install.

### Setup

Get an API key at
[platform.runloop.ai](https://platform.runloop.ai) and set it:

```bash
export RUNLOOP_API_KEY=your-key-here
```

The adapter is registered only when the variable is non-empty.

### Usage

```bash
pod create --provider runloop --name devbox-1
```

### Override keys

| Key                     | Type   | Default  | Description               |
|-------------------------|--------|----------|---------------------------|
| `runloop.blueprint`     | string | none     | Blueprint name            |
| `runloop.keep_alive`    | string | server   | Devbox lifetime (max 48h) |
| `runloop.resource_size` | string | server   | Preset size (see below)   |

`runloop.resource_size` takes one of `X_SMALL`, `SMALL`,
`MEDIUM`, `LARGE`, `X_LARGE`, `XX_LARGE`. `CUSTOM_SIZE` is
rejected: the adapter does not thread the custom CPU/memory
fields it needs. Unknown `runloop.*` keys are rejected too.

Unset keys are omitted from the create call, so Runloop's own
defaults apply (server-side keep-alive is 1 hour).

### Lifetime

Devboxes shut down when `runloop.keep_alive` elapses; the
documented ceiling is 48 hours. Suspended devboxes stop
consuming the window.

### Suspend and resume

`pod stop` suspends the devbox: the disk is snapshotted and
compute released. `pod start` resumes it and waits for running.
The snapshot is disk-only -- in-memory state and running
daemons are lost.

### Exec

Commands run through the API's async execution endpoint, polled
to completion, bounded at 15 minutes. A command that leaves
background children never reports completed, so daemon starts
surface as timeouts rather than hangs.

### SSH access

Each devbox has its own key pair. The adapter fetches it on
connect and writes two files under `~/.runloop/ssh_keys/`
(shared with Runloop's own CLI):

- `<devbox-id>.pem` -- the private key
- `<devbox-id>.conf` -- a ready-to-use `ssh_config` snippet

Runloop SSH is unreachable without a TLS ProxyCommand to their
gateway. The `SSHConfig` the connector returns carries it in its
`ProxyCommand` field, and every pod ssh/scp/rsync/forward builder
passes it as `-o ProxyCommand=...`. The snippet is the standalone
form for use outside pod:

```bash
ssh -F ~/.runloop/ssh_keys/<devbox-id>.conf <host-from-snippet>
```

Key materialization is best-effort. Exec and file transfer ride
the HTTP API and still work when it fails; only SSH-dependent
paths go dark.

Host keys are pinned per devbox, trust-on-first-use (`accept-new`,
no pre-seed: the Runloop API exposes no sshd host key). The
returned `SSHConfig`, and the `.conf` snippet, carry
`StrictHostKeyChecking accept-new`,
`HostKeyAlias runloop-<devbox-id>` and
`UserKnownHostsFile <state>/ssh/known_hosts/runloop-<devbox-id>`
(0600). A changed key is refused; `Forward` fails immediately
with the pin file path instead of waiting out the gateway
readiness window. `pod destroy` deletes the pin after the
shutdown succeeds (an already-terminal devbox counts).

### Port forwarding

Supported. `ssh -L` through the TLS ProxyCommand was measured
carrying traffic to a local loopback port on 2026-08-22.
Forward confirms one SSH handshake first: the gateway registers
a devbox 1-7 seconds after it reports running, and a tunnel
opened into that gap dies immediately.

Runloop's own tunnels product exposes public URLs only, which
no-public-ports forbids; pod never uses it.

## Runpod

GPU (and CPU) pods via Runpod's v2 REST API. The client is pure
Go and built into pod -- nothing to install.

### Setup

Get an API key at
[console.runpod.io](https://www.console.runpod.io/user/settings)
and set it:

```bash
export RUNPOD_API_KEY=your-key-here
```

The adapter is registered only when the variable is non-empty.

### Usage

```bash
pod create --provider runpod \
  --gpu "NVIDIA GeForce RTX 4090" --image runpod/pytorch
```

A create needs a compute request -- a GPU type, or
`runpod.cpu_flavor` for a CPU pod, but never both -- and an
image or `runpod.template`. Each is enforced before the call,
because a created GPU pod bills immediately.

### Override keys

| Key                   | Type   | Default | Description                    |
|-----------------------|--------|---------|--------------------------------|
| `runpod.cloud`        | string | none    | `secure` or `community` tier   |
| `runpod.cpu_flavor`   | string | none    | CPU flavor ID; makes it a CPU pod |
| `runpod.template`     | string | none    | Runpod template ID             |
| `runpod.data_center`  | string | none    | Data center ID, e.g. `EU-RO-1` |
| `runpod.volume_gb`    | int    | none    | Volume disk, min `10`          |
| `runpod.ports`        | string | none    | Extra ports, `8888/http,8080/tcp` |
| `runpod.ssh_key`      | string | `~/.ssh/id_ed25519` | Private key to inject |
| `runpod.boot_timeout` | string | `10m`   | How long Create waits for RUNNING |

Unknown `runpod.*` keys are rejected. CPU pods take a
power-of-two vCPU count (default 2). `runpod.volume_gb` mounts
at `/workspace`. The adapter always requests `22/tcp`; entries
in `runpod.ports` are added to it.

### SSH key injection

The `.pub` sibling of the resolved private key is injected as
both `PUBLIC_KEY` and `SSH_PUBLIC_KEY`. An explicit
`runpod.ssh_key` whose `.pub` is missing is an error; the
implicit default is allowed to be absent, in which case the pod
falls back to the account's registered keys.

### Transport

Runpod's v2 API exposes no exec, file-transfer, or tunnel
endpoint, so everything rides `ssh(1)`/`scp(1)` against the
endpoints the API reports:

- **direct** -- the pod's own sshd via its `22/tcp` mapping.
  Exec, upload, download, and forward all require it. It needs
  a running pod and a machine with a public IP; stopped pods
  have none.
- **proxy** -- Runpod's SSH gateway carries an interactive shell
  only (no SCP, SFTP, or port forwarding), so it backs
  `pod ssh` as a fallback and nothing else.

Host keys are pinned per pod, trust-on-first-use (`accept-new`,
no pre-seed: the Runpod API exposes no sshd host key). Exec,
upload, download, forward and `pod ssh` carry
`StrictHostKeyChecking=accept-new`, `HostKeyAlias=runpod-<id>`
and `UserKnownHostsFile=<state>/ssh/known_hosts/runpod-<id>`
(0600); the proxy gateway, which presents a different key, uses
the alias `runpod-<id>-proxy` in the same file. A changed key is
refused with an error naming the pin file. Stopping a pod wipes
its container disk, sshd key included, so `pod stop` and
`pod destroy` (also when the pod is already gone) delete the pin
after the provider call succeeds.

### Port forwarding not yet measured

`Forward` is implemented as `ssh -L` against the direct
endpoint, but the connector reports `CanForward() == false` and
`--computer-use` refuses on this provider. As of 2026-08-22 no
live pod has carried an `ssh -L` tunnel through this adapter --
it was built without credentials -- so the capability stays
undeclared rather than minting a URL onto an unproven tunnel.
Treat Runpod port forwarding as unverified.

### Stop wipes the container disk

`pod stop` releases compute and preserves the volume disk; the
pod moves to EXITED and bills at the storage-only rate. Two
documented caveats:

- the container disk is **wiped** on stop -- only data under
  `/workspace` survives
- `pod start` resumes onto the same host, so a GPU pod can come
  back with **zero GPUs** if the host's GPUs were rented out
  meanwhile. It is still running and billing; Start refuses to
  call that success and says to fetch data, then stop or
  terminate.

## SkyPilot

Multi-cloud GPU orchestration. SkyPilot provisions VMs across
AWS, GCP, Azure, Lambda, RunPod, and more.

### Setup

```bash
pip install 'skypilot[all]'
```

Configure cloud credentials per SkyPilot docs (e.g.
`aws configure`, `gcloud auth login`).

Verify:

```bash
sky check
```

### Usage

```bash
pod create --provider skypilot --gpu H100 --gpu-count 2
```

SkyPilot handles spot/on-demand selection, region failover,
and auto-shutdown. Pod shells out to the `sky` CLI.

### SSH access

`sky launch` writes an `ssh_config` entry named after the
cluster (user, key and proxy included). The connector's
`SSHConfig` is alias-only: `Host` is the cluster name and `User`
is empty, so every ssh/scp/rsync/forward builder emits the bare
alias (`ssh my-cluster`), never `@my-cluster`.

### Installing SkyPilot

If `sky` is not in PATH, install manually before running
`pod create`:

```bash
pip install "skypilot[aws]"   # or [gcp], [azure]
sky check
```

## Sprites

Fly.io Sprites -- CPU-only microVMs on a managed Ubuntu
environment, addressed by name, via the official Go SDK.

### Setup

Sprites authenticates through your Fly.io account. Run
`sprite org auth` to sign in, then set the token the Sprites
CLI and SDK already use:

```bash
export SPRITE_TOKEN=your-token-here
```

The adapter is registered only when the variable is non-empty.
`pod adapter install sprites` installs nothing; it reports which
credential to set.

### Usage

```bash
pod create --provider sprites --name sprite-1
```

### Override keys

| Key              | Type   | Default | Description       |
|------------------|--------|---------|-------------------|
| `sprites.region` | string | none    | Placement region  |

Unknown `sprites.*` keys are rejected.

### Unsupported spec fields

Create refuses rather than silently dropping what the platform
cannot honor:

- `gpu` / `gpu-count` -- sprites are a CPU-only tier
- `image` -- sprites run a managed Ubuntu environment
- env vars -- the SDK create call carries none; set them per
  command instead
- storage mounts -- sprite disk persists on its own

`cpu`, `ram`, and `disk` are passed through.

### Suspend and resume

`pod stop` is advisory: the API has no suspend verb. Sprites
suspend themselves on idle -- memory-frozen "warm" after ~30s,
fully "cold" after longer -- and compute billing stops with
them. Neither mode is selectable. Stop still fetches the sprite
so a bad name fails loudly.

`pod start` has no resume verb either; any request wakes the
sprite, so Start runs a no-op command through the exec channel
and waits for an answer (bounded at 90s).

### Transport

Not SSH-capable: exec, file transfer, and port forwarding all
ride the SDK's WebSocket and REST endpoints, and `SSHConfig`
returns nil. Port forwarding is supported and binds the local
end to loopback.

### SDK bug worked around

sprites-go v0.1.0's pooled control-channel protocol has drifted
from the live server: filesystem and proxy operations on it are
never answered and block forever. The adapter disables that
channel and uses the dedicated per-operation endpoints instead.
Every call is also raced against a deadline, so a ctx-ignoring
SDK regression returns an error naming the operation and sprite
rather than wedging the CLI.

## SSH-only

Bring your own machine. No provisioning -- pod manages
sessions on a box you already control.

### Override keys

SSH connection details are passed via `spec.overrides`:

| Key        | Type   | Default   | Description          |
|------------|--------|-----------|----------------------|
| `ssh.host` | string | required  | Hostname or IP       |
| `ssh.port` | int    | `22`      | SSH port             |
| `ssh.user` | string | `root`    | Remote username      |
| `ssh.key`  | string | `~/.ssh/id_rsa` | Private key path |

### Usage with CLI

```bash
pod create --provider ssh --name my-gpu-box
```

Then provide overrides in a spec file:

```yaml
provider: ssh
name: my-gpu-box
overrides:
  ssh.host: 10.0.1.50
  ssh.port: 22
  ssh.user: ubuntu
  ssh.key: ~/.ssh/gpu-key
```

```bash
pod create -f pod.yaml
```

### Usage notes

- `start` verifies SSH reachability via ping
- `stop` is advisory (no-op on remote side)
- `destroy` removes pod from local store only; the machine
  is not terminated
- Host keys: your own machine, so pod adds no host-key options.
  ssh uses your normal `known_hosts` and `StrictHostKeyChecking`
  setting (and `~/.ssh/config`), exactly as a plain `ssh` would

## Candidates

The following adapters require no design changes to
implement. The adapter interface is stable:

| Candidate    | Transport     | Use case                    |
|--------------|---------------|-----------------------------|
| Codespaces   | GitHub API    | GitHub-native dev envs      |
| Gitpod       | CLI/API       | Cloud dev environments      |
| Lambda Cloud | HTTP API      | On-demand GPU instances     |
| Fly Machines | CLI/API       | Edge compute with GPUs      |

## Computer-use support

`pod create --computer-use` needs a display stack on the pod;
the terminal view (`pod launch viewer --terminal`) needs only
tmux over SSH. See
[ADR-014](adr/adr-014-screenshare-view-only.md).

The two views ask different things of an adapter, and the answers
come apart. The GUI view needs a local port forward and nothing
else, so its gate is the connector's `CanForward`. The terminal
view needs a shell to attach tmux over, so its gate is a non-nil
`SSHConfig`. Docker is the adapter where the two disagree.

| Adapter  | GUI display                       | Terminal view    |
|----------|-----------------------------------|------------------|
| AWS      | Full (ssh -L)                     | Full             |
| Daytona  | Unsupported (no SSH transport) -- errors | Unsupported (no SSH) |
| DigitalOcean | Full (ssh -L)                 | Full             |
| Docker   | Image-dependent (needs X11 libs)  | Unsupported (no SSH) |
| E2B      | Unsupported (ephemeral) — errors  | Full             |
| exe.dev  | Full (ssh -L, measured)           | Full             |
| GCP      | Full (ssh -L)                     | Full             |
| Hetzner  | Full (ssh -L)                     | Full             |
| Mock     | Simulated                         | Simulated        |
| Modal    | Opt-in (public tunnel; declared ports) | Unsupported (no SSH) |
| OpenShell | Image-dependent (needs X11 libs)  | Full             |
| Runloop  | Full (ssh -L, measured)           | Config written; see below |
| Runpod   | Unsupported (not yet measured) — errors | Full (direct endpoint) |
| SkyPilot | Full                              | Full             |
| Sprites  | Full (SDK proxy, not SSH)         | Unsupported (no SSH) |
| SSH-only | Full                              | Full             |

Docker forwards through socat and carries no SSH transport, so it
serves the GUI view and refuses the terminal one. Its GUI entry
stays image-dependent because the display stack still needs X11
libraries in the image; what the adapter guarantees is the
forward, not the packages.

E2B is terminal-only for two reasons: its Desktop SDK live view
is E2B-hosted and internet-reachable, which no-public-ports
forbids, and the e2b connector's `Forward` is unimplemented.

Runloop serves the GUI view through `ssh -L` over its TLS
ProxyCommand (measured live; see the Runloop section). Its
terminal entry carries a caveat: the connector returns a real
`SSHConfig`, but the session only connects through the
ProxyCommand in the written `.conf` snippet, which `pod ssh`'s
managed config does not thread yet.

Sprites forwards over the SDK's own proxy endpoint rather than
SSH, so it serves the GUI view and refuses the terminal one.

Runpod is the inverse: its direct endpoint carries a real shell,
so the terminal view works, but `CanForward` reports false and
`--computer-use` is refused at create time. `Forward` is
implemented as `ssh -L`, yet no live pod has ever carried that
tunnel through this adapter, so the capability stays undeclared
rather than minting a URL onto an unproven tunnel. See
[Runpod — port forwarding not yet measured](#port-forwarding-not-yet-measured).

Modal forwards through a loopback relay onto Modal's tunnel
infrastructure and carries no SSH transport, so like docker it
serves the GUI view and refuses the terminal one. The catch is
where the tunnel terminates: Modal's endpoint is public and
unauthenticated, so the GUI view requires declaring the noVNC
port in `modal.unencrypted_ports` at create time — an explicit
acknowledgement of that exposure. Undeclared ports refuse to
forward. See [Modal — port forwarding](#port-forwarding-is-a-public-tunnel).

exe.dev serves both views over its direct SSH channel: a real
`SSHConfig` carries the terminal view, and `ssh -L` carries the
GUI one (measured live 2026-08-24 — HTTP 200 through the tunnel
to a server on the VM). The display stack is not preinstalled in
exeuntu, so its GUI entry carries docker's split: the adapter
guarantees the forward, not the packages — `exedev.setup_script`
is the install hook. exe.dev's built-in `https_url` proxy is
never used for the viewer: it is internet-reachable when shared,
the same property that disqualified E2B's hosted view.

An adapter opts into the GUI view by implementing
`domain.PortForwarder` and returning true. Silence means
incapable, so a new adapter that forgets to declare the
capability gets a refused view rather than a URL pointing at a
port nothing serves.

## Auto-install

Control whether pod offers to install missing adapter
dependencies automatically:

```bash
# Enable (skip interactive prompts)
pod config set adapter.auto-install true

# Disable (default; always prompt)
pod config set adapter.auto-install false
```

When enabled, pod runs the install commands silently and
retries the failed operation.

## Adapter status

Check which adapters are available on your system:

```bash
pod adapter list
```

Install a specific adapter's prerequisites:

```bash
pod adapter install skypilot
pod adapter install daytona
pod adapter install e2b
```

Built-in adapters (`mock`, `ssh`) always show as available.

`runloop`, `runpod`, `modal`, and `sprites` install nothing --
their clients ship inside pod, so `pod adapter install <name>`
only tells you which credential to set.
