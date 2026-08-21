# US-0123 — Computer-Use Lifecycle

**ID**: US-0123
**Feature**: SSH & Remote Access
**Persona**: [Power-User Dev](../personas/individuals/power-user-dev.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P2

## Story

As a Power-User Developer, I want the display stack to follow
the pod's own lifecycle so that watching an agent never leaves
stray display processes behind.

## Acceptance Scenarios

1. **Given** pod `my-rig` has computer-use and is running,
   **When** I run `pod stop my-rig`,
   **Then** display stack and SSH forward are torn down with the
   pod; `pod.computer-use.stopped` emitted with reason
   `pod_stopped`.

2. **Given** a display stack is already running on `my-rig`,
   **When** I run `pod start my-rig` again,
   **Then** the existing stack is reused — re-forward only, no
   second `Xvnc`.

3. **Given** a viewer sits idle past
   `computer-use.idle-timeout`,
   **When** the timeout elapses,
   **Then** the stack is torn down; `pod.computer-use.stopped`
   emitted with reason `idle_timeout`.

4. **Given** the stack was torn down by idle timeout,
   **When** I run `pod launch viewer` again,
   **Then** the stack restarts and the view reopens.

5. **Given** pod `my-rig` has computer-use,
   **When** I run `pod show my-rig`,
   **Then** computer-use state and the local view port are
   reported alongside the pod's other fields.

6. **Given** pod `my-rig` has computer-use,
   **When** I run `pod destroy my-rig`,
   **Then** no display processes or forwards survive the pod.

## Tests

### Integration

- `internal/cli/computeruse_test.go` — start/stop/destroy tear the
  stack down with the pod and carry the right stop reason
- `internal/cli/computeruse_surface_test.go` — the full verb
  sequence on the mock adapter, no seam installed
- `internal/cli/computeruse_view_test.go` — `show` reports state
  and the local view port

### Unit

- `internal/cli/computerusedriver_test.go` — driver up/down,
  session clearing, lifecycle events, reuse heartbeat
- `internal/computeruse/display_test.go` — stack reuse and
  teardown convergence
- `internal/computeruse/session_test.go` — idle accounting
- `internal/computeruse/events_test.go` — event topics, payloads,
  stop reasons

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Stack stops with the pod | `TestStopTearsDisplayDown`, `TestSSHDriverPublishesLifecycleEvents` | Covered |
| 2 | Idempotent restart | `TestStartTwiceStartsOneStack`, `TestEnsureTwiceStartsOneXvnc`, `TestStartReapplyConverges` | Covered |
| 3 | Idle timeout teardown | — | Planned |
| 4 | Restart after idle teardown | — | Planned |
| 5 | State reported by `show` | `TestShowReportsComputerUseInTable`, `TestShowReportsViewURLInJSON` | Covered |
| 6 | Destroy leaves nothing behind | `TestDestroyTearsDownAndClearsSession`, `TestSSHDriverDownClearsSession` | Covered |

Scenarios 3 and 4 have no test because nothing enforces the
timeout yet. The parts exist and are tested —
`computer-use.idle-timeout` config key, `Session.IdleFor`,
`SessionStore.IdleSince` (`TestIdleSince`), the
`idle_timeout` stop reason (`TestStoppedPayload`), and the reuse
heartbeat that keeps a live session out of the reap set
(`TestSSHDriverReuseTouchesSession`) — but no reaper calls
`IdleSince` and tears the stack down. Scenario 4's restart path
is the same reuse path scenario 2 covers; only its idle-teardown
premise is unreachable.
