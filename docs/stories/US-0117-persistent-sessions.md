# US-0117 — Persistent Sessions

**ID**: US-0117
**Feature**: SSH & Remote Access
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P0

## Story

As an AI Researcher, I want my work to survive SSH disconnects
so that closing my laptop doesn't kill running processes.

## Acceptance Scenarios

1. **Given** pod `my-rig` is running,
   **When** I run `pod ssh my-rig`,
   **Then** tmux session auto-created or reattached.

2. **Given** SSH disconnects (network drop, laptop close),
   **When** I run `pod ssh my-rig` again,
   **Then** previous tmux session reattached; all processes alive.

3. **Given** model is serving via `pod model serve`,
   **When** SSH session drops and reconnects,
   **Then** model still serving; no restart needed.

## Tests

### E2E

- `tests/e2e/ssh_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/ssh/session_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Auto tmux attach | — | Planned |
| 2 | Reattach after disconnect | — | Planned |
| 3 | Model survives disconnect | — | Planned |
