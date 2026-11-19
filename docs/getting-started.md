# Getting Started

From zero to coding with your own model on your own hardware
in six commands.

## Prerequisites

- Go 1.26+
- SSH key pair (for cloud/remote providers)
- Cloud credentials (optional; mock adapter works without)

## Install

```bash
go install hop.top/pod/cmd/pod@latest
```

Verify:

```bash
pod --version
```

## Configure a provider

For a first run, use the `mock` provider — no cloud
credentials required:

```bash
pod create --provider mock my-first-pod
```

Check available adapters:

```bash
pod adapter list
```

Output:

```text
mock       built-in
ssh        built-in
skypilot   not installed
daytona    not installed
e2b        not installed
```

To use a cloud provider, install its adapter first:

```bash
pod adapter install skypilot
```

See [adapters.md](adapters.md) for per-provider setup.

## Create your first pod

With mock (no real resources):

```bash
pod create --provider mock --gpu A100 --gpu-count 2
```

With SkyPilot (real cloud GPU):

```bash
pod create --provider skypilot --gpu H100 --gpu-count 2
```

With SSH (bring your own machine):

```bash
pod create --provider ssh \
  --name my-box
```

The SSH adapter reads connection details from
`spec.overrides`. See [adapters.md](adapters.md#ssh-only).

Preview without provisioning:

```bash
pod create --provider mock --gpu A100 --dry-run
```

## Deploy a model

Serve a model using the built-in vLLM template registry:

```bash
pod model serve Qwen/Qwen2.5-Coder-32B-Instruct
```

Pod resolves the model ID against known templates
(Qwen-Coder-32B, Qwen-Coder-7B, GLM-9B, DeepSeek-V3) and
applies best-tested vLLM flags automatically.

For smaller hardware, try a 7B model:

```bash
pod model serve Qwen/Qwen2.5-Coder-7B-Instruct
```

Check running models:

```bash
pod model ps
```

See [models.md](models.md) for templates, custom args, and
multi-model setups.

## Launch a coding tool

Run Claude Code on the pod:

```bash
pod launch claude
```

The agent runs in a tmux session on the pod and your terminal
attaches. Install it on the pod first and log in there with its own
flow; pod never carries tokens. Run the same command again to
reattach.

To run the agent on your machine against your self-hosted model:

```bash
pod launch claude --local --model Qwen/Qwen2.5-Coder-32B-Instruct
```

Pod forwards the local port and sets `OPENAI_API_BASE` and
`OPENAI_API_KEY` so the tool talks to your self-hosted model.

## Monitor resources

View live GPU, CPU, and memory utilization:

```bash
pod top
```

## List and inspect pods

```bash
pod ps                  # list all pods
pod ps --format wide    # detailed table
pod show my-pod         # single pod detail
pod show my-pod -o json # JSON output
```

## Stop and restart

```bash
pod stop my-pod         # pause the pod
pod start my-pod        # resume it
```

## Cleanup

Destroy a pod and release its resources. On a terminal this
prompts for confirmation; in scripts and other non-TTY contexts
it refuses unless confirmation is granted up front. The default
policy `delete-requires-note` also insists on `--note|-n` for the
audit trail:

```bash
pod destroy my-pod --note "training complete"
```

Force destroy (no confirmation; implies the global
`--confirm=yes`, so it also works non-interactively):

```bash
pod destroy my-pod --force --note "decom-001"
```

Keep attached storage:

```bash
pod destroy my-pod --keep-storage --note "snapshot before tear-down"
```

For policy authoring + override recipes see
[pod/policies.md](pod/policies.md) and
[pod/policy-migration.md](pod/policy-migration.md).

## Switch active pod

When managing multiple pods, set which one commands target
by default:

```bash
pod use my-other-pod
```

## Spec files

Define a pod declaratively in `pod.yaml`:

```yaml
provider: skypilot
name: dev-box
gpus:
  type: H100
  count: 2
image: nvidia/cuda:12.4-devel
```

Create from spec:

```bash
pod create -f pod.yaml
```

CLI flags override spec file values. See
[configuration.md](configuration.md#podyaml-spec-file) for
the full spec format.

## Command aliases

Most commands have short aliases:

| Command   | Aliases           |
|-----------|-------------------|
| `create`  | `new`, `add`      |
| `destroy` | `rm`, `del`       |
| `ps`      | `ls`, `list`      |
| `show`    | `info`, `inspect` |
| `start`   | `up`, `resume`    |
| `stop`    | `down`, `halt`    |
| `use`     | `switch`, `ctx`   |

## Next steps

- [Adapter configuration](adapters.md)
- [Model serving](models.md)
- [Configuration reference](configuration.md)
