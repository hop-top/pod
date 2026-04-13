# US-0120 — Manual GPU Selection

**ID**: US-0120
**Feature**: Model Management
**Persona**: [Power-User Dev](../personas/individuals/power-user-dev.md)
**Priority**: P2

## Story

As a Power-User Developer, I want to specify exactly how many
GPUs a model uses so that I can control tensor parallelism.

## Acceptance Scenarios

1. **Given** pod has 8x H100,
   **When** I run `pod model serve DeepSeek-V3-685B --gpus 8`,
   **Then** model deployed with 8-way tensor parallel.

2. **Given** pod has 4x H100,
   **When** I run `pod model serve Model --gpus 8`,
   **Then** error: pod has 4 GPUs, requested 8.

## Tests

### E2E

- `tests/e2e/model_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/model/serve_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Explicit GPU count | — | Planned |
| 2 | Exceeds available error | — | Planned |
