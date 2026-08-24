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
                        +-- Runloop    (VM devboxes)
```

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

### Installing SkyPilot

If `sky` is not in PATH, install manually before running
`pod create`:

```bash
pip install "skypilot[aws]"   # or [gcp], [azure]
sky check
```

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

## Runloop

VM devboxes with real suspend/resume, via Runloop's REST API.
The client is pure Go, hand-written against Runloop's published
OpenAPI spec -- nothing to install.

### Setup

Get an API key at
[platform.runloop.ai](https://platform.runloop.ai) and set it:

```bash
export RUNLOOP_API_KEY=your-key-here
```

### Usage

```bash
pod create --provider runloop --name devbox-1
```

### Override keys

| Key                     | Type   | Default | Description                  |
|-------------------------|--------|---------|------------------------------|
| `runloop.blueprint`     | string | none    | Blueprint name for the image |
| `runloop.keep_alive`    | string | `1h`    | Devbox lifetime (max `48h`)  |
| `runloop.resource_size` | string | `SMALL` | Preset size (see below)      |

Sizes: `X_SMALL` (0.5 vCPU / 1 GiB) through `XX_LARGE`
(8 vCPU / 32 GiB). The default `SMALL` is 1 vCPU / 2 GiB.

### Lifetime

Devboxes shut themselves down after `runloop.keep_alive`
(Runloop's server-side default is 1 hour; ceiling 48 hours).
Suspended devboxes stop consuming the window. Thread a longer
lifetime through the override, or construct the adapter with
`WithKeepAlive`.

### Suspend and resume

`pod stop` suspends the devbox: the disk is snapshotted and
compute released. `pod start` resumes from that snapshot. The
snapshot is disk-only -- in-memory state and running processes
do not survive; daemons restart on resume.

### SSH access

Each devbox has a per-devbox SSH key pair. The adapter fetches
it on connect and writes two files under
`~/.runloop/ssh_keys/` (shared with Runloop's own CLI):

- `<devbox-id>.pem` -- the private key
- `<devbox-id>.conf` -- a ready-to-use `ssh_config` snippet

Runloop SSH rides a TLS ProxyCommand to their gateway, which
pod's SSH config plumbing does not carry yet; the snippet is
the working form (the host is the long per-devbox name from the
snippet, not the devbox id):

```bash
ssh -F ~/.runloop/ssh_keys/<devbox-id>.conf <host-from-snippet>
```

### Port forwarding

Supported, and measured: `ssh -L` through Runloop's TLS
ProxyCommand carries traffic to a local loopback port (verified
live 2026-08-22). `Forward` opens exactly that tunnel, binding
the local end to 127.0.0.1 explicitly, after first confirming
one SSH handshake -- the gateway registers fresh devboxes a few
seconds after they report running, and a tunnel opened into
that gap dies.

Runloop's own tunnels product exposes public URLs only, which
no-public-ports forbids; pod never uses it.

## Modal

Ephemeral CPU/GPU sandboxes on [modal.com](https://modal.com),
driven through the official Go SDK's gRPC control plane —
nothing to install, only credentials to configure.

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

The adapter is discovered when either the env-var pair or
`~/.modal.toml` is present.

### Usage

```bash
pod create --provider modal --name sandbox-1
pod create --provider modal --gpu T4 --name gpu-rig
```

### Configuration

```yaml
provider: modal
name: sandbox-1
overrides:
  modal.app: "pod"             # Modal App to create under
  modal.timeout: "1h"          # max lifetime (default 1h)
  modal.idle_timeout: "10m"    # idle kill switch (default 10m)
  modal.unencrypted_ports: "6080"   # see warning below
```

Modal bills per second, so the lifetime defaults are short on
purpose: an orphaned sandbox self-terminates server-side after
`modal.idle_timeout` without activity and at `modal.timeout` no
matter what.

### Lifecycle

Sandboxes cannot be paused or resumed. `pod stop` and
`pod start` refuse with the real story: the sandbox keeps
running (and billing) until destroyed or timed out. Use
`pod destroy`.

### Port forwarding — public tunnels

`pod` forwards to a Modal sandbox by relaying a loopback-bound
local port onto a Modal tunnel. The relay's local end binds
`127.0.0.1` only, but the tunnel's far end is a **public,
unauthenticated internet endpoint** (`*.modal.host`) for the
sandbox's whole lifetime — Modal performs no authentication on
unencrypted tunnels, and anyone who learns the host:port can
connect.

Because of that, tunnel ports are strictly opt-in: a port is
only exposed when listed in `modal.unencrypted_ports` at create
time, and forwarding to an undeclared port fails with that
remedy. Whatever listens on a declared port must carry its own
authentication, or be something you accept exposing. Declaring
a port is that acknowledgement.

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
| SkyPilot | Full                              | Full             |
| SSH-only | Full                              | Full             |
| Daytona  | Full (persistent workspace)       | Full             |
| Docker   | Image-dependent (needs X11 libs)  | Unsupported (no SSH) |
| E2B      | Unsupported (ephemeral) — errors  | Full             |
| Runloop  | Full (ssh -L, measured)           | Config written; see below |
| Modal    | Opt-in (public tunnel; declared ports) | Unsupported (no SSH) |
| Mock     | Simulated                         | Simulated        |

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

Modal forwards through a loopback relay onto Modal's tunnel
infrastructure and carries no SSH transport, so like docker it
serves the GUI view and refuses the terminal one. The catch is
where the tunnel terminates: Modal's endpoint is public and
unauthenticated, so the GUI view requires declaring the noVNC
port in `modal.unencrypted_ports` at create time — an explicit
acknowledgement of that exposure. Undeclared ports refuse to
forward. See [Modal — port forwarding](#port-forwarding--public-tunnels).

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
