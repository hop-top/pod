# US-0203 — Launch Dry Run

**ID**: US-0203
**Feature**: Developer Tooling
**Persona**: [Product Engineer](../personas/individuals/product-engineer.md)
**Related Personas**:
[Power-User Dev](../personas/individuals/power-user-dev.md)
**Priority**: P2

## Story

As a Product Engineer, I want to see what env vars and config
`pod launch` would set without spawning the tool.

## Acceptance Scenarios

1. **Given** model is serving,
   **When** I run `pod launch claude --dry-run`,
   **Then** output shows:
    - env vars that would be set
    - port forwarding that would happen
    - command that would be executed
    - no process spawned

## Tests

### E2E

- `tests/e2e/launch_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/launch/dryrun_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Dry run output | — | Planned |
