# US-0119 — vLLM Passthrough

**ID**: US-0119
**Feature**: Model Management
**Persona**: [Power-User Dev](../personas/individuals/power-user-dev.md)
**Priority**: P2

## Story

As a Power-User Developer, I want to pass raw vLLM arguments so
that I can tune low-level performance metrics.

## Acceptance Scenarios

1. **Given** pod is active,
   **When** I run `pod model serve Qwen2.5-Coder-32B --
   --max-num-batched-tokens 4096 --quantization fp8`,
   **Then** raw args forwarded to vLLM engine verbatim.

2. **Given** passthrough args conflict with pod-managed flags,
   **When** conflict detected,
   **Then** warning printed; passthrough wins.

## Tests

### E2E

- `tests/e2e/model_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/model/serve_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Raw passthrough | — | Planned |
| 2 | Conflict warning | — | Planned |
