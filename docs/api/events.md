# Pod Bus Events API

- **Author:** jadb
- **Date:** 2026-04-13
- **Status:** Draft

---

## Payload Conventions

All events share a common base envelope. Domain-specific fields
appear under `data`.

```json
{
  "event": "pod.<domain>.<action>",
  "timestamp": "2026-04-13T14:22:01.003Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {}
}
```

| Field       | Type   | Description                          |
|-------------|--------|--------------------------------------|
| `event`     | string | Dot-delimited event name             |
| `timestamp` | string | ISO 8601 UTC                         |
| `pod_name`  | string | Human-readable pod name              |
| `pod_id`    | string | Unique pod identifier                |
| `data`      | object | Domain-specific payload; may be `{}` |

---

## Pod Lifecycle

### pod.created

Fires after pod provisioned and ready.

```json
{
  "event": "pod.created",
  "timestamp": "2026-04-13T14:22:01.003Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "image": "ubuntu-22.04-cuda",
    "gpu": "A100",
    "region": "us-east-1"
  }
}
```

### pod.destroyed

Fires after pod torn down and cleaned.

```json
{
  "event": "pod.destroyed",
  "timestamp": "2026-04-13T14:30:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "reason": "user_request",
    "uptime_seconds": 4319
  }
}
```

### pod.started

Fires after stopped pod resumed.

```json
{
  "event": "pod.started",
  "timestamp": "2026-04-13T15:00:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "resumed_from": "stopped"
  }
}
```

### pod.stopped

Fires after running pod paused.

```json
{
  "event": "pod.stopped",
  "timestamp": "2026-04-13T15:10:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "reason": "user_request"
  }
}
```

### pod.context.switched

Fires after active pod changed via `pod use`.

```json
{
  "event": "pod.context.switched",
  "timestamp": "2026-04-13T15:12:00.000Z",
  "pod_name": "staging-01",
  "pod_id": "pod_b2e91f4d",
  "data": {
    "previous_pod_id": "pod_8f3a2c1e",
    "previous_pod_name": "dev-gpu-01"
  }
}
```

---

## SSH

### pod.ssh.connected

Fires after SSH session established.

```json
{
  "event": "pod.ssh.connected",
  "timestamp": "2026-04-13T15:15:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "session_id": "sess_a1b2c3",
    "user": "jadb",
    "remote_addr": "10.0.0.42"
  }
}
```

### pod.ssh.disconnected

Fires after SSH session ended.

```json
{
  "event": "pod.ssh.disconnected",
  "timestamp": "2026-04-13T15:45:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "session_id": "sess_a1b2c3",
    "duration_seconds": 1800
  }
}
```

---

## Model

### pod.model.serving

Fires when model deploy started (not yet ready).

```json
{
  "event": "pod.model.serving",
  "timestamp": "2026-04-13T16:00:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "model": "llama-3-70b",
    "port": 8080
  }
}
```

### pod.model.ready

Fires when model healthy and accepting requests.

```json
{
  "event": "pod.model.ready",
  "timestamp": "2026-04-13T16:02:30.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "model": "llama-3-70b",
    "port": 8080,
    "startup_ms": 150000
  }
}
```

### pod.model.stopped

Fires when model process terminated.

```json
{
  "event": "pod.model.stopped",
  "timestamp": "2026-04-13T17:00:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "model": "llama-3-70b",
    "exit_code": 0
  }
}
```

### pod.model.unhealthy

Fires when model health check failed.

```json
{
  "event": "pod.model.unhealthy",
  "timestamp": "2026-04-13T17:05:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "model": "llama-3-70b",
    "check": "http_probe",
    "consecutive_failures": 3
  }
}
```

---

## Launch

### pod.launch.started

Fires when dev tool spawned.

```json
{
  "event": "pod.launch.started",
  "timestamp": "2026-04-13T16:10:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "tool": "code-server",
    "port": 8443
  }
}
```

### pod.launch.stopped

Fires when dev tool exited.

```json
{
  "event": "pod.launch.stopped",
  "timestamp": "2026-04-13T18:10:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "tool": "code-server",
    "exit_code": 0,
    "duration_seconds": 7200
  }
}
```

---

## Sync

### pod.sync.started

Fires when file sync operation began.

```json
{
  "event": "pod.sync.started",
  "timestamp": "2026-04-13T16:20:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "direction": "push",
    "paths": ["src/", "configs/"]
  }
}
```

### pod.sync.completed

Fires when file sync operation finished.

```json
{
  "event": "pod.sync.completed",
  "timestamp": "2026-04-13T16:20:12.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "direction": "push",
    "files_transferred": 47,
    "bytes": 1048576,
    "duration_ms": 12000
  }
}
```

### pod.env.synced

Fires after env vars pushed to remote.

```json
{
  "event": "pod.env.synced",
  "timestamp": "2026-04-13T16:25:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "count": 12,
    "source": "dotenv"
  }
}
```

### pod.forward.opened

Fires when port forward established.

```json
{
  "event": "pod.forward.opened",
  "timestamp": "2026-04-13T16:30:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "local_port": 3000,
    "remote_port": 3000,
    "protocol": "tcp"
  }
}
```

### pod.forward.closed

Fires when port forward torn down.

```json
{
  "event": "pod.forward.closed",
  "timestamp": "2026-04-13T17:30:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "local_port": 3000,
    "remote_port": 3000,
    "reason": "user_request"
  }
}
```

---

## Computer-use

### pod.computer-use.started

Fires when the display stack comes up on a computer-use pod,
or a terminal view attaches.

```json
{
  "event": "pod.computer-use.started",
  "timestamp": "2026-08-20T15:00:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "mode": "gui",
    "session_id": "ses_a1b2c3d4",
    "local_port": 6080
  }
}
```

`local_port` — GUI view only; omitted for terminal views.

### pod.computer-use.stopped

Fires when the stack goes down with the pod, or on idle
teardown.

```json
{
  "event": "pod.computer-use.stopped",
  "timestamp": "2026-08-20T15:42:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "mode": "gui",
    "session_id": "ses_a1b2c3d4",
    "reason": "idle_timeout",
    "duration_seconds": 2520
  }
}
```

`reason` — `pod_stopped`, `pod_destroyed`, or `idle_timeout`.

---

## Storage

### pod.storage.mounted

Fires when NFS/network storage attached.

```json
{
  "event": "pod.storage.mounted",
  "timestamp": "2026-04-13T14:22:05.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "mount_path": "/mnt/datasets",
    "type": "nfs",
    "source": "nfs://storage.internal/datasets"
  }
}
```

### pod.storage.unmounted

Fires when storage detached.

```json
{
  "event": "pod.storage.unmounted",
  "timestamp": "2026-04-13T14:30:00.000Z",
  "pod_name": "dev-gpu-01",
  "pod_id": "pod_8f3a2c1e",
  "data": {
    "mount_path": "/mnt/datasets",
    "reason": "pod_destroy"
  }
}
```

---

## Consumers

Known bus subscribers:

| Consumer | Reacts to                                   | Purpose                              |
|----------|---------------------------------------------|--------------------------------------|
| wsm      | `pod.created`, `pod.destroyed`, `pod.context.switched` | Workspace/pod registry sync |
| tlc      | `pod.created`, `pod.started`, `pod.stopped` | Task lifecycle state transitions     |
| asm      | `pod.model.*`, `pod.ssh.*`, `pod.computer-use.*` | Agent session management        |
| eva      | `pod.model.unhealthy`, `pod.sync.*`         | Health evaluation and alerting       |
