# US-0304 — Port Forwarding

**ID**: US-0304
**Feature**: SSH & Remote Access
**Persona**: [Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P1

## Story

As a Product Engineer, I want to forward specific ports from my
pod so that I can access remote services locally.

## Acceptance Scenarios

1. **Given** pod `my-rig` is running,
   **When** I run `pod forward my-rig 3000:3000`,
   **Then** localhost:3000 tunneled to pod:3000.

2. **Given** active forwards exist,
   **When** I run `pod forward my-rig --list`,
   **Then** table of active port mappings shown.

## Tests

### E2E

- `tests/e2e/forward_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/ssh/forward_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Explicit port forward | — | Planned |
| 2 | List active forwards | — | Planned |
