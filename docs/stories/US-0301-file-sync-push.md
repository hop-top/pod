# US-0301 — File Sync Push

**ID**: US-0301
**Feature**: File Sync
**Persona**: [Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P1

## Story

As a Product Engineer, I want to push local files to my pod so
that I can deploy code without manual scp.

## Acceptance Scenarios

1. **Given** pod `my-rig` is running,
   **When** I run `pod sync my-rig push ./data /workspace/data`,
   **Then** files transferred; count and size shown.

2. **Given** destination dir does not exist,
   **When** push runs,
   **Then** directory created on remote.

## Tests

### E2E

- `tests/e2e/sync_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/sync/push_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Push with stats | — | Planned |
| 2 | Auto-create remote dir | — | Planned |
