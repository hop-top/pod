# US-0122 — Terminal Screenshare

**ID**: US-0122
**Feature**: SSH & Remote Access
**Persona**: [Power-User Dev](../personas/individuals/power-user-dev.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P2

## Story

As a Power-User Developer, I want to watch my agent's terminal
session read-only so that I can follow its work on pods that
have no GUI stack.

## Acceptance Scenarios

1. **Given** an agent runs in a tmux session on pod `my-rig`,
   **When** I run `pod share my-rig --terminal`,
   **Then** I attach read-only (`tmux attach-session -r`) to
   that session.

2. **Given** I am attached read-only,
   **When** I type into the viewer,
   **Then** no keystrokes reach the agent's session.

3. **Given** pod runs on an adapter without GUI support,
   **When** I run `pod share --terminal`,
   **Then** terminal share works — it needs only tmux over SSH.

4. **Given** no tmux session exists on the pod,
   **When** I run `pod share --terminal`,
   **Then** error: no session to view; suggests `pod ssh`.

## Tests

### E2E

- `tests/e2e/share_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/share/terminal_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Read-only tmux attach | — | Planned |
| 2 | Input not forwarded | — | Planned |
| 3 | Works without GUI stack | — | Planned |
| 4 | No-session error | — | Planned |
