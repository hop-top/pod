# US-0406 — Hardware Validation

**ID**: US-0406
**Feature**: Model Management
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Related Personas**:
[Power-User Dev](../personas/individuals/power-user-dev.md)
**Priority**: P0

## Story

As an Infrastructure Specialist, I want pod to block model
deployment when GPU resources are insufficient so that OOM
crashes are prevented.

## Acceptance Scenarios

1. **Given** pod has 2x H100 (160GB VRAM),
   **When** I try to serve a model needing 8x H100,
   **Then** error with GPU requirements + suggestion to create
   a larger pod.

2. **Given** pod has A100 GPUs,
   **When** model requires H100-specific features (FP8 native),
   **Then** warning about GPU type mismatch.

3. **Given** pod has sufficient resources,
   **When** I serve a model,
   **Then** no validation error; deploy proceeds.

## Tests

### E2E

- `tests/e2e/errors_test.go::TestE2E_Errors_GPUTypeWithoutCount`
- `tests/e2e/errors_test.go::TestE2E_Errors_GPUCountWithoutType`
- `tests/e2e/errors_test.go::TestE2E_Errors_NegativeGPUCount`


### Unit

- `internal/model/validate_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Insufficient GPU error | — | Planned |
| 2 | GPU type mismatch warning | — | Planned |
| 3 | Pass validation | — | Planned |
| Err | GPU type without count | `errors_test.go::TestE2E_Errors_GPUTypeWithoutCount` | Done |
| Err | GPU count without type | `errors_test.go::TestE2E_Errors_GPUCountWithoutType` | Done |
| Err | Negative GPU count | `errors_test.go::TestE2E_Errors_NegativeGPUCount` | Done |
