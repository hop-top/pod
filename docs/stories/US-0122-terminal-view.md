# US-0122 — Terminal View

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
   **When** I run `pod launch viewer --terminal`,
   **Then** I attach read-only (`tmux attach-session -r`) to
   that session.

2. **Given** I am attached read-only,
   **When** I type into the viewer,
   **Then** no keystrokes reach the agent's session — only
   `detach-client` and `switch-client` bindings respond — and
   my window size does not resize the agent's session.

3. **Given** a pod created without `--computer-use`,
   **When** I run `pod launch viewer --terminal`,
   **Then** the terminal view works — it needs only tmux over
   SSH, no display stack.

4. **Given** no tmux session exists on the pod,
   **When** I run `pod launch viewer --terminal`,
   **Then** error: no session to view; suggests `pod ssh`.

5. **Given** I am attached read-only,
   **When** I try to scroll back through earlier output,
   **Then** copy-mode is unavailable and I see the live tail
   only — a documented tmux limitation, not a pod bug.

## Tests

### E2E

- `tests/e2e/computeruse_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/computeruse/terminal_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Read-only tmux attach | — | Planned |
| 2 | Input and resize not forwarded | — | Planned |
| 3 | Works without display stack | — | Planned |
| 4 | No-session error | — | Planned |
| 5 | Live tail only, no scrollback | — | Planned |
