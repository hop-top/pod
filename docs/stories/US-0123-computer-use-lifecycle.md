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

### E2E

- `tests/e2e/computeruse_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/computeruse/lifecycle_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Stack stops with the pod | — | Planned |
| 2 | Idempotent restart | — | Planned |
| 3 | Idle timeout teardown | — | Planned |
| 4 | Restart after idle teardown | — | Planned |
| 5 | State reported by `show` | — | Planned |
| 6 | Destroy leaves nothing behind | — | Planned |
