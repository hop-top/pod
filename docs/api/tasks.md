# Tasks API — tlc Integration

**Author**: jadb
**Date**: 2026-04-13
**Status**: Draft

Pod operations can link to tlc tasks for audit trail, workflow
gating, and multi-agent coordination. All linking is opt-in.

---

## Overview

tlc (Task Line CLI) orchestrates multi-agent work via tasks and
tracks. Pod integrates as a task-aware tool: operations report
start/completion back to tlc so agents and humans share one
timeline of what happened and why.

Two operations form the integration surface:

- `task.link` — bind a pod operation to a tlc task ID
- `task.complete` — mark linked task done on success

---

## Task Linking

### How It Works

Pod discovers the current task context, then writes link metadata
into the tlc task's activity log. The link is informational; it
does not block the pod operation.

### Discovery Order

Pod resolves the active task ID using this precedence:

1. **Explicit flag** — `--task <id>` on any pod command
2. **Environment variable** — `TLC_TASK_ID` (set by tlc when
   dispatching agents)
3. **Config file** — `.tlc/current-task` in the working
   directory or any parent (written by `tlc task claim`)
4. **None** — operation proceeds unlinked

```text
--task T-0042          # highest priority
TLC_TASK_ID=T-0042     # agent dispatch
.tlc/current-task      # claimed task context
(no link)              # standalone use
```

### Link Metadata

When a link is established, pod writes the following record:

| Field       | Type   | Description                                    |
|-------------|--------|------------------------------------------------|
| `task_id`   | string | tlc task identifier (e.g. `T-0042`)            |
| `operation` | string | pod command that triggered the link             |
| `pod_name`  | string | target pod name                                |
| `timestamp` | string | ISO 8601 UTC                                   |
| `result`    | string | `pending`, `success`, or `error`               |

Example link record:

```json
{
  "task_id": "T-0042",
  "operation": "create",
  "pod_name": "copper-heron",
  "timestamp": "2026-04-13T14:22:08Z",
  "result": "pending"
}
```

---

## Operations

### task.link

Associate a pod operation with a tlc task. Fires at operation
start; result is `pending` until the operation completes.

**CLI**:

```text
pod create --provider runpod --gpus H100:2 --task T-0042
pod model serve llama3-70b --task T-0042
```

**Auto-detect** (no flag needed when env/config present):

```text
export TLC_TASK_ID=T-0042
pod create --provider runpod --gpus H100:2
# link created automatically
```

**Supported commands**:

- `pod create`
- `pod destroy`
- `pod start` / `pod stop`
- `pod model serve`
- `pod model stop`
- `pod exec`
- `pod sync push` / `pod sync pull`

Any command not listed above ignores the task context silently.

### task.complete

Mark the linked task as done when the pod operation succeeds.
Fires after the operation's primary action finishes without error.

**Rules**:

- Only fires when `--task-complete` flag is set, OR when
  `TLC_TASK_AUTOCOMPLETE=true` is in the environment
- Default: pod updates the link record to `success` but does
  NOT complete the task (leaves that to the user or agent)
- Completion calls `tlc task complete <id>` under the hood
- If the operation errors, result is set to `error` and
  completion is skipped regardless of flags

**CLI**:

```text
pod model serve llama3-70b --task T-0042 --task-complete
```

**Environment**:

```text
export TLC_TASK_ID=T-0042
export TLC_TASK_AUTOCOMPLETE=true
pod model serve llama3-70b
# on success: task T-0042 marked DONE
```

---

## Completion Semantics

| Scenario                    | Link result | Task status    |
|-----------------------------|-------------|----------------|
| Op succeeds, no auto-complete | `success` | unchanged      |
| Op succeeds + `--task-complete` | `success` | DONE         |
| Op fails                    | `error`     | unchanged      |
| Op fails + `--task-complete`  | `error`   | unchanged      |
| No task context             | (no link)   | N/A            |

Design rationale: most pod operations are steps within a larger
workflow. Auto-completing a task on every `pod create` would
close tasks prematurely. Explicit opt-in keeps the agent or
human in control.

---

## Track Integration

tlc tracks group related tasks into a logical unit of work
(e.g. "deploy ML pipeline", "benchmark model variants"). Pod
operations map to tracks through their linked tasks.

### Typical Flow

```text
# 1. Create track + tasks
tlc track create "Deploy Llama3-70b" --type feature --id deploy-llama3
tlc task create "Provision H100 pod" --track deploy-llama3
tlc task create "Serve model" --track deploy-llama3
tlc task create "Run eval suite" --track deploy-llama3

# 2. Claim + execute with pod
tlc task claim T-0050
pod create --provider runpod --gpus H100:2
# link auto-created via .tlc/current-task

tlc task complete T-0050
tlc task claim T-0051
pod model serve llama3-70b --task-complete
# T-0051 -> DONE, track progress updates

tlc task claim T-0052
pod exec eval-rig "python run_eval.py" --task-complete
# T-0052 -> DONE
# track "deploy-llama3" -> all tasks done -> completed
```

### Track Auto-Transition

- Claiming a task linked to a `pending` track transitions the
  track to `active` (standard tlc behavior, not pod-specific)
- Pod does not directly modify track status; it acts through
  task completion only
- When all tasks in a track reach DONE, tlc transitions the
  track to `completed`

### Querying Track Progress

```text
tlc track show deploy-llama3
# shows per-task status, linked pod operations, timestamps

tlc task list --track deploy-llama3
# T-0050  DONE         Provision H100 pod
# T-0051  DONE         Serve model
# T-0052  IN_PROGRESS  Run eval suite
```

---

## Environment Variables

| Variable                 | Purpose                              |
|--------------------------|--------------------------------------|
| `TLC_TASK_ID`            | Current task ID for auto-linking     |
| `TLC_TASK_AUTOCOMPLETE`  | `true` to auto-complete on success   |

Both are typically set by tlc when dispatching agent work. Manual
use is supported for scripting and CI pipelines.

---

## Errors

- **Unknown task ID**: pod warns but does not block the
  operation. Link record is written with a `warn` annotation.
- **tlc binary not found**: linking is silently skipped; pod
  operates standalone.
- **Completion fails**: pod logs the error; the operation itself
  is unaffected (completion is fire-and-forget).
