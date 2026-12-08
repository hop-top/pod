# Configuration

Pod stores configuration as YAML in the XDG config directory.
Use `pod config` commands to read and write settings.

## Config file location

```text
~/.config/pod/config.yaml
```

Respects `XDG_CONFIG_HOME`. If set, config lives at
`$XDG_CONFIG_HOME/pod/config.yaml`.

Initialize with defaults:

```bash
pod config init
```

## Config commands

```bash
pod config get <key>          # read a value
pod config set <key> <value>  # write a value
pod config list               # show all key-value pairs
```

## Config keys

All keys, their types, and defaults:

| Key             | Type   | Default   | Description                    |
|-----------------|--------|-----------|--------------------------------|
| `pod.name.dict` | string | `docker`  | Dictionary for name generation |
| `pod.name.fmt`  | string | `%name%`  | Name format template           |
| `launch.tool`   | string | `-`       | Default tool for `pod launch`  |
| `launch.runtime` | string | `auto`   | Pod-side runtime for `pod launch` agents |
| `vllm.build`    | string | `release` | vLLM build variant             |
| `env.sync`      | bool   | `false`   | Sync env vars to remote pod    |
| `computer-use.enabled` | bool | `false` | Computer-use on for new pods |
| `computer-use.idle-timeout` | int | `1800` | Seconds before idle teardown |
| `computer-use.port` | int | `0`       | Local noVNC port (`0` = auto)  |

### YAML structure

```yaml
pod:
  name:
    dict: docker
    fmt: "%name%"
launch:
  tool: "-"
  runtime: auto
vllm:
  build: release
env:
  sync: "false"
computer-use:
  enabled: "false"
  idle-timeout: 1800
  port: 0
```

### Examples

```bash
# Use sci-fi names
pod config set pod.name.dict sci

# Include GPU info in pod names
pod config set pod.name.fmt "%name%-%gpus%"

# Set Claude Code as default launch tool
pod config set launch.tool claude

# Enable env var sync
pod config set env.sync true
```

## Dictionary system

Pod generates names by picking random words from
dictionaries. Dictionaries are plain text files with one word
per line (UTF-8, `#` comments).

### Built-in dictionaries

Seven dictionaries are embedded at compile time:

| Name       | Theme                          |
|------------|--------------------------------|
| `docker`   | Docker-style adjective-noun    |
| `nato`     | NATO phonetic alphabet         |
| `pokemon`  | Pokemon names                  |
| `sci`      | Sci-fi characters/ships        |
| `norse`    | Norse mythology                |
| `celestial`| Stars and constellations       |
| `elements` | Chemical elements              |

Set the active dictionary:

```bash
pod config set pod.name.dict pokemon
```

### Custom dictionaries

Add a dictionary from a local file:

```bash
pod config dict add mythical /path/to/mythical.txt
```

Dictionaries are stored in
`~/.local/share/pod/dicts/<name>.txt` (respects
`XDG_DATA_HOME`).

### Remote dictionaries (gh: shorthand)

Install a dictionary from GitHub:

```text
gh:owner/repo/path/to/dict.txt
```

This resolves to:

```text
https://raw.githubusercontent.com/owner/repo/main/path/to/dict.txt
```

### Dictionary management

```bash
pod config dict list             # list all dicts
pod config dict preview <name>   # sample words
pod config dict add <name> <src> # install from file/URL
pod config dict remove <name>    # remove (builtins protected)
```

Built-in dictionaries cannot be removed.

## Naming format tokens

The `pod.name.fmt` key controls how pod names are generated.
Tokens are enclosed in `%` delimiters.

### All 19 tokens

| Token      | Resolves to                     | Example        |
|------------|---------------------------------|----------------|
| `%name%`   | Random word from dictionary     | `phoenix`      |
| `%seq%`    | Monotonic counter (per process) | `1`, `2`, `3`  |
| `%rand%`   | 4-char hex random string        | `a3f1`         |
| `%date%`   | Current date (YYYYMMDD)         | `20260413`     |
| `%time%`   | Current time (HHMM)            | `1430`         |
| `%ts%`     | Unix timestamp                  | `1776300000`   |
| `%user%`   | Current OS username             | `jadb`         |
| `%host%`   | Machine hostname                | `macbook`      |
| `%provider%` | Pod provider name             | `skypilot`     |
| `%region%` | Cloud region                    | `us-east-1`    |
| `%zone%`   | Cloud zone                      | `us-east-1a`   |
| `%gpu%`    | GPU type                        | `A100`         |
| `%gpus%`   | GPU type with count             | `A100x2`       |
| `%vram%`   | VRAM in GB                      | `80`           |
| `%ngpu%`   | Number of GPUs                  | `2`            |
| `%image%`  | Container image basename        | `cuda`         |
| `%build%`  | vLLM build variant              | `release`      |
| `%os%`     | Operating system                | `linux`        |
| `%arch%`   | CPU architecture                | `amd64`        |

### Format examples

```bash
# Default: random word only
pod config set pod.name.fmt "%name%"
# Result: phoenix

# Word + GPU info
pod config set pod.name.fmt "%name%-%gpus%"
# Result: phoenix-A100x2

# Date-stamped with user
pod config set pod.name.fmt "%user%-%date%-%seq%"
# Result: jadb-20260413-1

# Detailed naming
pod config set pod.name.fmt "%name%-%gpu%-%ngpu%gpu-%vram%gb"
# Result: phoenix-A100-2gpu-80gb

# Provider-prefixed
pod config set pod.name.fmt "%provider%-%name%-%rand%"
# Result: skypilot-phoenix-a3f1
```

Unknown tokens pass through as literals:
`%foo%` stays as `%foo%` in the output.

When context values are empty, tokens fall back:

| Token      | Fallback value |
|------------|----------------|
| `%provider%`, `%region%`, `%zone%`, `%gpu%`, `%build%` | `unknown` |
| `%gpus%` (no GPU set) | `nogpu` |
| `%vram%` (no VRAM)    | `0`     |
| `%image%` (no image)  | `noimage` |
| `%os%`, `%arch%`      | runtime value (GOOS/GOARCH) |
| `%user%`, `%host%`    | `unknown` (on error) |

## pod.yaml spec file

Define pod configuration declaratively. CLI flags override
spec file values.

### Full spec format

```yaml
# Required
provider: skypilot    # any registered provider — see the list below

# Optional
name: my-pod
image: nvidia/cuda:12.4-devel

gpus:
  type: H100
  count: 2

storage:
  - source: /data/models
    target: /mnt/models
    fstype: nfs

env:
  HF_TOKEN: hf_xxxxx
  CUDA_VISIBLE_DEVICES: "0,1"

vllm_build: release

# Provider-specific overrides
overrides:
  ssh.host: 10.0.1.50
  ssh.port: 22
  ssh.user: ubuntu
  ssh.key: ~/.ssh/id_rsa
```

### Using spec files

```bash
# Create from spec
pod create -f pod.yaml

# Override spec values with flags
pod create -f pod.yaml --gpu H100 --gpu-count 4

# Preview without provisioning
pod create -f pod.yaml --dry-run
```

### Validation rules

- `gpus.type` and `gpus.count` must both be set or both
  be empty
- `gpus.count` must be positive when set
<!-- [[[cog
import subprocess
cog.out(subprocess.check_output(
    ["go", "run", "./internal/tools/providersmd", "config-list"],
    text=True))
]]] -->
- Provider must be one of: `aws`, `daytona`, `digitalocean`, `docker`,
  `e2b`, `exedev`, `gcp`, `hetzner`, `mock`, `modal`, `openshell`,
  `runloop`, `runpod`, `skypilot`, `sprites`, `ssh`
<!-- [[[end]]] -->

## adapter.auto-install (planned)

> **Note:** This key is not yet wired into the typed
> config struct. It is read via the generic config map
> but has no effect today. See
> [adapters.md](adapters.md) for manual install steps.
