# US-0305 — Auto Port Detection

**ID**: US-0305
**Feature**: SSH & Remote Access
**Persona**: [Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P2

## Story

As a Product Engineer, I want pod to auto-detect and forward
common ports (Jupyter, TensorBoard, vLLM) so that I don't
manage port mappings manually.

## Acceptance Scenarios

1. **Given** pod `my-rig` has Jupyter on 8888 and TensorBoard
   on 6006,
   **When** I run `pod forward my-rig --auto`,
   **Then** both ports detected and forwarded.

2. **Given** `pod ssh` connects,
   **When** `ssh.auto_forward=true` in config,
   **Then** common ports forwarded on connect.

## Tests

### E2E

- `tests/e2e/forward_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/ssh/autoforward_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Auto-detect ports | — | Planned |
| 2 | Forward on SSH connect | — | Planned |
