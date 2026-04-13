# US-0302 — File Sync Pull

**ID**: US-0302
**Feature**: File Sync
**Persona**: [Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P1

## Story

As a Product Engineer, I want to pull files from my pod so that
I can retrieve results and artifacts.

## Acceptance Scenarios

1. **Given** pod `my-rig` has files at `/workspace/results`,
   **When** I run
   `pod sync my-rig pull /workspace/results ./results`,
   **Then** files transferred to local dir.

## Tests

### E2E

- `tests/e2e/sync_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/sync/pull_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Pull with stats | — | Planned |
