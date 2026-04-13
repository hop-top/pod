# US-0303 — File Sync Watch

**ID**: US-0303
**Feature**: File Sync
**Persona**: [Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P2

## Story

As a Product Engineer, I want continuous file sync between local
and remote so that my pod always has the latest code.

## Acceptance Scenarios

1. **Given** pod `my-rig` is running,
   **When** I run
   `pod sync my-rig watch ./src /workspace/src`,
   **Then** changes synced on save until Ctrl+C.

2. **Given** watch is running,
   **When** I save a file locally,
   **Then** file appears on remote within 2s.

## Tests

### E2E

- `tests/e2e/sync_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/sync/watch_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Watch mode | — | Planned |
| 2 | Sub-2s sync | — | Planned |
