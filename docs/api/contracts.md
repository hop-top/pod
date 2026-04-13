# Pod Contracts API (eva integration)

- **Author:** jadb
- **Date:** 2026-04-13
- **Status:** Draft

---

## Overview

Pod uses [eva](https://hop.top/eva) (Enforcement & Validation for
Agents) to validate configs and operations before execution.
Declarative YAML contracts define constraints; violations fail fast
before any resource provisioning or mutation occurs.

Flow:

1. User issues command (e.g. `pod create`, `pod model serve`)
2. Pod loads applicable contracts (bundled + user overrides)
3. eva evaluates input against contract constraints
4. On violation: abort with structured error (or warn, per level)
5. On pass: proceed to execute

---

## Contract File Format

Contracts are YAML files with a standard structure.

```yaml
kind: contract
name: contract.validate.pod-spec
version: 1
description: Validate pod creation spec

constraints:
  - field: gpus
    op: lte
    value: 8
    level: error
    message: "GPU count must not exceed 8"

  - field: provider
    op: in
    value: [runpod, lambda, coreweave]
    level: error
    message: "Unknown provider"

  - field: image
    op: matches
    value: "^[a-z0-9][a-z0-9._-]+$"
    level: warning
    message: "Image name should follow naming convention"
```

| Field          | Type     | Description                                       |
|----------------|----------|---------------------------------------------------|
| `kind`         | string   | Always `contract`                                 |
| `name`         | string   | Dot-delimited contract identifier                 |
| `version`      | int      | Schema version                                    |
| `description`  | string   | Human-readable purpose                            |
| `constraints`  | list     | Ordered constraint definitions                    |

### Constraint Fields

| Field     | Type   | Description                                          |
|-----------|--------|------------------------------------------------------|
| `field`   | string | Dot-path to validated field                          |
| `op`      | string | Operator: `eq`, `neq`, `in`, `lte`, `gte`, `matches` |
| `value`   | any    | Expected value, set, or pattern                      |
| `level`   | string | `error` or `warning`                                 |
| `message` | string | Human-readable violation message                     |

---

## Contract Types

### contract.validate.pod-spec

Validates pod creation arguments before provisioning.

**Validates:**

- GPU count within allowed range
- Provider is known/supported
- Image name format valid
- Storage mount paths well-formed

**Example contract:**

```yaml
kind: contract
name: contract.validate.pod-spec
version: 1
description: Validate pod creation spec

constraints:
  - field: gpus
    op: lte
    value: 8
    level: error
    message: "GPU count exceeds maximum (8)"

  - field: provider
    op: in
    value: [runpod, lambda, coreweave]
    level: error
    message: "Provider not supported"

  - field: image
    op: matches
    value: "^[a-z0-9][a-z0-9._/-]+$"
    level: error
    message: "Invalid image name format"

  - field: storage.mount_path
    op: matches
    value: "^/mnt/[a-z0-9_-]+$"
    level: warning
    message: "Mount path should be under /mnt/"
```

**Example violation:**

```text
error: contract violation [contract.validate.pod-spec]
  constraint: gpus <= 8
  actual:     12
  message:    GPU count exceeds maximum (8)
  action:     blocked
```

---

### contract.validate.model-deploy

Validates model deployment arguments before serving.

**Validates:**

- Memory requirement fits available GPU VRAM
- Context length within model's supported range
- GPU count does not exceed pod's allocated GPUs

**Example contract:**

```yaml
kind: contract
name: contract.validate.model-deploy
version: 1
description: Validate model deployment args

constraints:
  - field: memory_gb
    op: lte
    value: "$pod.gpu_vram_total"
    level: error
    message: "Model memory exceeds available VRAM"

  - field: context_length
    op: lte
    value: "$model.max_context"
    level: error
    message: "Context length exceeds model maximum"

  - field: gpus
    op: lte
    value: "$pod.gpus"
    level: error
    message: "Requested GPUs exceed pod allocation"
```

Note: `$pod.*` and `$model.*` are runtime-resolved references.
eva resolves these from pod state and model metadata before
evaluation.

**Example violation:**

```text
error: contract violation [contract.validate.model-deploy]
  constraint: memory_gb <= $pod.gpu_vram_total (80)
  actual:     120
  message:    Model memory exceeds available VRAM
  action:     blocked
```

---

### contract.validate.config

Validates configuration values before applying.

**Validates:**

- Naming dict exists and is loadable
- Format tokens reference valid fields
- Registered tools point to known binaries

**Example contract:**

```yaml
kind: contract
name: contract.validate.config
version: 1
description: Validate config values

constraints:
  - field: naming.dict
    op: neq
    value: ""
    level: error
    message: "Naming dict must not be empty"

  - field: naming.format
    op: matches
    value: "^[a-z{}_-]+$"
    level: error
    message: "Format tokens contain invalid characters"

  - field: launch.tools
    op: each_in
    value: [code-server, jupyter, cursor, nvim]
    level: warning
    message: "Unrecognized tool; may fail at launch"
```

**Example violation:**

```text
warning: contract violation [contract.validate.config]
  constraint: launch.tools each_in [code-server, ...]
  actual:     ["code-server", "emacs-tui"]
  message:    Unrecognized tool; may fail at launch
  action:     proceed (warning)
```

---

## Enforcement Levels

| Level     | Behavior                                         |
|-----------|--------------------------------------------------|
| `error`   | Blocks execution; command aborts with exit code 1 |
| `warning` | Prints message to stderr; execution proceeds     |

Multiple violations in a single evaluation are collected and
reported together. If any constraint is `error`-level, the entire
operation is blocked.

---

## Custom Contracts

Users add contracts to override or extend bundled defaults.

### Location

```text
~/.config/pod/contracts/*.yaml
```

Files are loaded alphabetically. User contracts merge with bundled
contracts; same-name constraints in user files override bundled
ones.

### Example: limit GPUs to 4

```yaml
kind: contract
name: contract.validate.pod-spec
version: 1
description: Team policy - max 4 GPUs

constraints:
  - field: gpus
    op: lte
    value: 4
    level: error
    message: "Team policy: max 4 GPUs per pod"
```

### Example: restrict to RunPod only

```yaml
kind: contract
name: contract.validate.pod-spec
version: 1
description: Only allow RunPod provider

constraints:
  - field: provider
    op: in
    value: [runpod]
    level: error
    message: "Policy: only RunPod provider allowed"
```

### Merge behavior

- User contract with same `name` as bundled: user constraints
  appended after bundled constraints
- User constraint with same `field` + `op` as bundled: user
  constraint replaces bundled
- To disable a bundled constraint: override with a permissive
  value (e.g. `gpus lte 9999`)

---

## Contract Locations

| Source  | Path                                | Priority  |
|---------|-------------------------------------|-----------|
| Bundled | `internal/contracts/*.yaml`         | Base      |
| User    | `~/.config/pod/contracts/*.yaml`    | Override  |

Bundled contracts ship with the `pod` binary. User contracts
are optional; create the directory and add files as needed.

---

## See Also

- [Pod Bus Events API](events.md) -- eva subscribes to bus
  events for health evaluation
- [ADR-009: hop.top Family](../adr/adr-009-hop-top-family.md)
  -- eva's role in the ecosystem
