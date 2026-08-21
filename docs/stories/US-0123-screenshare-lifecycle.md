# US-0123 — Screenshare Session Lifecycle

**ID**: US-0123
**Feature**: SSH & Remote Access
**Persona**: [Power-User Dev](../personas/individuals/power-user-dev.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P2

## Story

As a Power-User Developer, I want share sessions to start, stop,
and clean up predictably so that watching an agent never leaves
stray display processes on my pod.

## Acceptance Scenarios

1. **Given** a GUI share is active on `my-rig`,
   **When** I run `pod share my-rig --stop`,
   **Then** display stack and SSH forward are torn down;
   `pod.share.stopped` emitted with reason `user_request`.

2. **Given** a share is active,
   **When** I run `pod share status`,
   **Then** active share sessions are listed with mode, pod, and
   local port.

3. **Given** a share sits idle past `share.idle-timeout`,
   **When** the timeout elapses,
   **Then** the stack is torn down; `pod.share.stopped` emitted
   with reason `idle_timeout`.

4. **Given** a display stack is already running on the pod,
   **When** I run `pod share` again,
   **Then** the existing stack is reused — re-forward and reopen,
   no second Xvfb.

## Tests

### E2E

- `tests/e2e/share_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/share/lifecycle_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Explicit stop teardown | — | Planned |
| 2 | Status listing | — | Planned |
| 3 | Idle timeout teardown | — | Planned |
| 4 | Idempotent restart | — | Planned |
