# UHP Hooks API

**Author**: jadb
**Date**: 2026-04-13
**Status**: Draft

---

Pod exposes lifecycle hook points via the Universal Hooks Protocol
(UHP). External tools register handlers that execute before or after
specific events. Pod declares the hook points; UHP manages dispatch.

## Hook Lifecycle Flow

Every hookable action follows a three-phase sequence:

```text
  pre-<action>         action          post-<action>
  +-----------+     +-----------+     +------------+
  | validate  |---->| execute   |---->| notify     |
  | gate      |     | provision |     | record     |
  | prepare   |     | mutate    |     | integrate  |
  +-----------+     +-----------+     +------------+
       |                                    |
       | non-zero exit                      | non-zero exit
       v                                    v
    ACTION ABORTED                     WARNING LOGGED
    (error returned)                   (action unchanged)
```

- Pre-hooks run sequentially before the action
- Post-hooks run sequentially after the action completes
- Multiple handlers per hook; execution order = registration order

## Blocking Semantics

**Pre-hooks** are gates. A handler returning non-zero exit code
aborts the action. The error message propagates to the caller.
Use case: enforce policy, validate quotas, check preconditions.

**Post-hooks** are advisory. A handler returning non-zero exit
code emits a warning but does not roll back the completed action.
Use case: notify, register, log, update external systems.

| Phase | Non-zero exit | Effect |
|-------|---------------|--------|
| pre   | Blocks action | Action never starts; error returned to caller |
| post  | Warning only  | Action already complete; warning logged |

## Hook Reference

### Pod Lifecycle

#### pre-create

- **Fires**: before provisioning a new pod
- **Context vars**:
  - `POD_NAME` — requested pod name
  - `POD_PROVIDER` — target provider (runpod, lambda, etc.)
  - `POD_GPUS` — GPU spec string (e.g. `H100:2`)
  - `POD_REGION` — requested region (if set)
  - `POD_SPEC_FILE` — path to spec file (if used)
- **Example**: reject pods exceeding team GPU quota

#### post-create

- **Fires**: after pod is ready and SSH-accessible
- **Context vars**:
  - `POD_NAME` — final pod name
  - `POD_ID` — provider-assigned identifier
  - `POD_PROVIDER` — provider used
  - `POD_IP` — public IP address
  - `POD_SSH_PORT` — SSH port
  - `POD_GPUS` — GPU spec allocated
- **Example**: register pod in inventory; post Slack notification

#### pre-destroy

- **Fires**: before teardown begins
- **Context vars**:
  - `POD_NAME` — pod to destroy
  - `POD_ID` — provider identifier
  - `POD_PROVIDER` — provider
  - `POD_UPTIME` — seconds since creation
- **Example**: snapshot attached storage before deletion

#### post-destroy

- **Fires**: after provider confirms resource released
- **Context vars**:
  - `POD_NAME` — destroyed pod name
  - `POD_ID` — former provider identifier
  - `POD_PROVIDER` — provider
  - `POD_COST_TOTAL` — accumulated cost (if available)
- **Example**: release DNS record; log final cost to billing

#### pre-start

- **Fires**: before resuming a stopped pod
- **Context vars**:
  - `POD_NAME`, `POD_ID`, `POD_PROVIDER`
  - `POD_STOPPED_DURATION` — seconds since last stop
- **Example**: verify provider region still has capacity

#### post-start

- **Fires**: after pod is running again
- **Context vars**:
  - `POD_NAME`, `POD_ID`, `POD_PROVIDER`
  - `POD_IP` — (possibly new) IP address
  - `POD_SSH_PORT`
- **Example**: re-mount shared storage; restart monitoring agent

#### pre-stop

- **Fires**: before pausing a running pod
- **Context vars**:
  - `POD_NAME`, `POD_ID`, `POD_PROVIDER`
  - `POD_UPTIME` — seconds since last start
- **Example**: gracefully shut down model server; flush logs

#### post-stop

- **Fires**: after pod is paused
- **Context vars**:
  - `POD_NAME`, `POD_ID`, `POD_PROVIDER`
  - `POD_COST_SESSION` — cost for this run session
- **Example**: update dashboard status; pause billing meter

### SSH

#### pre-ssh

- **Fires**: before opening SSH connection
- **Context vars**:
  - `POD_NAME`, `POD_ID`, `POD_IP`, `POD_SSH_PORT`
  - `SSH_USER` — connecting user
- **Example**: rotate SSH keys; push latest dotfiles

#### post-ssh

- **Fires**: after SSH session disconnects
- **Context vars**:
  - `POD_NAME`, `POD_ID`
  - `SSH_USER`
  - `SSH_DURATION` — session length in seconds
- **Example**: log session duration; capture shell history

### Model Serving

#### pre-model-serve

- **Fires**: before deploying a model to the pod
- **Context vars**:
  - `POD_NAME`, `POD_ID`
  - `MODEL_NAME` — model identifier
  - `MODEL_SOURCE` — registry or path
  - `MODEL_VRAM_REQUIRED` — estimated VRAM in MiB
  - `POD_VRAM_AVAILABLE` — available VRAM in MiB
- **Example**: validate VRAM fits; check model license

#### post-model-serve

- **Fires**: after model endpoint is healthy
- **Context vars**:
  - `POD_NAME`, `POD_ID`
  - `MODEL_NAME`
  - `MODEL_ENDPOINT` — serving URL
  - `MODEL_PORT` — serving port
- **Example**: register endpoint in gateway; run smoke test

#### pre-model-stop

- **Fires**: before stopping a running model
- **Context vars**:
  - `POD_NAME`, `POD_ID`
  - `MODEL_NAME`
  - `MODEL_UPTIME` — seconds since model started serving
- **Example**: drain in-flight requests; snapshot metrics

#### post-model-stop

- **Fires**: after model process terminated
- **Context vars**:
  - `POD_NAME`, `POD_ID`
  - `MODEL_NAME`
  - `MODEL_VRAM_RELEASED` — VRAM freed in MiB
- **Example**: release GPU memory; update capacity dashboard

### Tool Launch

#### pre-launch

- **Fires**: before spawning a tool (IDE, agent, etc.)
- **Context vars**:
  - `POD_NAME`, `POD_ID`
  - `LAUNCH_TOOL` — tool name (e.g. `cursor`, `claude`)
  - `LAUNCH_MODE` — local or remote
- **Example**: verify tool installed; validate API credentials

#### post-launch

- **Fires**: after tool process exits
- **Context vars**:
  - `POD_NAME`, `POD_ID`
  - `LAUNCH_TOOL`
  - `LAUNCH_DURATION` — session length in seconds
  - `LAUNCH_EXIT_CODE` — tool exit code
- **Example**: log session; clean up port forwards

## Handler Registration

Pod declares hook points; it does not manage handler registration
directly. UHP handles discovery, ordering, and dispatch.

Conceptual registration flow:

```text
  tool/plugin                 uhp                     pod
  ----------              ----------              ----------
  register handler  --->  store handler
                          (hook, priority,
                           binary/script)
                                                  emit hook
                          match handlers    <---  point
                          exec in order
                          collect results
                          return verdict    --->  proceed or
                                                  abort
```

Handlers are typically scripts or binaries. UHP invokes them
with hook context exported as environment variables.

## Error Handling

### Pre-hook failure

1. Handler exits non-zero
2. Pod receives error from UHP
3. Action is **not started**
4. Error message from handler stderr propagates to user
5. Remaining pre-hook handlers for that event are skipped

```text
$ pod create my-rig --gpus H100:4
Error: pre-create hook "quota-check" failed (exit 1):
  Team GPU quota exceeded (requested: 4, available: 2)
```

### Post-hook failure

1. Action has already completed successfully
2. Handler exits non-zero
3. Warning logged; remaining post-hooks still execute
4. User sees warning but action result is preserved

```text
$ pod destroy my-rig
Pod "my-rig" destroyed.
Warning: post-destroy hook "dns-release" failed (exit 1):
  DNS record not found — may have been removed manually.
```

### Multiple handlers

When multiple handlers registered for the same hook:

- **Pre**: execute in priority order; first failure aborts
- **Post**: execute in priority order; failures do not stop others
