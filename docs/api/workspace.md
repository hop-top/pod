# Workspace API (wsm Integration)

- **Author:** jadb
- **Date:** 2026-04-13
- **Status:** Draft

## Overview

Pod registers itself as a workspace resource in wsm (Workspace &
Session Manager). This lets wsm track pod lifecycle events, surface
pods in workspace context, and enable cross-tool discovery.

wsm is a portable, event-sourced workspace log. It tracks messages,
tool calls, and file changes across editors and machines. Pod emits
structured events so wsm users see pods alongside other resources.

## Integration Model

Pod communicates with wsm via resource operations. Each operation
emits an event to the workspace log. Events are append-only;
wsm materializes current state from the event stream.

```text
pod create ──> resource.register ──> wsm event log
pod start  ──> resource.status   ──> wsm event log
pod stop   ──> resource.status   ──> wsm event log
pod destroy -> resource.deregister > wsm event log
```

## Resource Metadata

Each pod resource carries the following metadata:

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Pod name (naming system, e.g. `crimson-falcon`) |
| `provider` | string | Cloud provider (`runpod`, `lambda`, `aws`, `gcp`) |
| `gpus` | string | GPU spec (`H100:2`, `A100:4`) |
| `region` | string | Deployment region (`us-east-1`, `eu-west-1`) |
| `status` | string | Current lifecycle state (see Status Transitions) |
| `models` | []string | Model names currently served via vLLM |
| `cost_hr` | float | Estimated cost per hour in USD |

## Operations

### resource.register

Emitted on `pod create`. Registers the pod as a workspace resource.

```json
{
  "operation": "resource.register",
  "resource_type": "pod",
  "resource_id": "crimson-falcon",
  "metadata": {
    "name": "crimson-falcon",
    "provider": "runpod",
    "gpus": "H100:2",
    "region": "us-east-1",
    "status": "created",
    "models": [],
    "cost_hr": 5.40
  }
}
```

### resource.status

Emitted on lifecycle transitions: start, model serve, stop.
Carries only changed fields plus `status`.

Running (after `pod start`):

```json
{
  "operation": "resource.status",
  "resource_id": "crimson-falcon",
  "metadata": {
    "status": "running"
  }
}
```

Serving (after `pod model serve`):

```json
{
  "operation": "resource.status",
  "resource_id": "crimson-falcon",
  "metadata": {
    "status": "serving",
    "models": ["Qwen2.5-Coder-32B"]
  }
}
```

Stopped (after `pod stop`):

```json
{
  "operation": "resource.status",
  "resource_id": "crimson-falcon",
  "metadata": {
    "status": "stopped",
    "models": []
  }
}
```

### resource.deregister

Emitted on `pod destroy`. Removes the pod from the workspace.

```json
{
  "operation": "resource.deregister",
  "resource_id": "crimson-falcon"
}
```

## Status Transitions

```text
created ──> running ──> serving ──> stopped ──> destroyed
              ^            |           |
              |            v           |
              +--- running <---+-------+
```

- **created** -- pod provisioned, not yet started
- **running** -- pod booted, SSH available, no model served
- **serving** -- vLLM active, model(s) accepting requests
- **stopped** -- pod halted, resources retained
- **destroyed** -- pod terminated, resource deregistered

Transitions map to CLI commands:

| From | To | Trigger |
|------|----|---------|
| created | running | `pod start` or auto-start on create |
| running | serving | `pod model serve <model>` |
| serving | running | `pod model stop` |
| running | stopped | `pod stop` |
| serving | stopped | `pod stop` |
| stopped | running | `pod start` |
| stopped | destroyed | `pod destroy` |
| created | destroyed | `pod destroy` |

## wsm Queries

wsm users discover pods through standard workspace context queries.
No pod-specific commands required; wsm surfaces resources by type.

List all pod resources in current workspace:

```bash
wsm workspace show <workspace> --json \
  | jq '.resources[] | select(.type == "pod")'
```

Find pods with a running model:

```bash
wsm workspace show <workspace> --json \
  | jq '.resources[] | select(.type == "pod" and .status == "serving")'
```

Get cost summary for active pods:

```bash
wsm workspace show <workspace> --json \
  | jq '[.resources[] | select(.type == "pod" and .status != "destroyed")] | map(.metadata.cost_hr) | add'
```

Agents and editors using wsm context automatically see available
pods. A tool like Claude Code can discover which pods are serving
models and route requests accordingly -- no manual configuration.

## Event Sourcing Notes

- Events are immutable; wsm appends, never mutates
- Replay the log to reconstruct pod state at any point
- `resource.status` events carry partial metadata (changed fields)
- wsm materializes full state by folding events in order
- Cross-machine: wsm syncs the log; pod state follows
