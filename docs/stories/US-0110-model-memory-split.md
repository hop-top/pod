# US-0110 — Model Memory Split

**ID**: US-0110
**Feature**: Model Management
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Power-User Dev](../personas/individuals/power-user-dev.md)
**Priority**: P1

## Story

As an AI Researcher, I want to restrict a model to a percentage
of GPU memory so that I can run multiple models concurrently.

## Acceptance Scenarios

1. **Given** pod has 2x H100,
   **When** I run `pod model serve ModelA --memory 50%` then
   `pod model serve ModelB --memory 50%`,
   **Then** both models run; each uses half VRAM.

2. **Given** pod has 80GB VRAM total,
   **When** I run `pod model serve BigModel --memory 120%`,
   **Then** error: memory percentage cannot exceed 100%.

3. **Given** two models running at 50% each,
   **When** I run `pod model ps`,
   **Then** MEM% column shows 50% for each.

## Tests

### E2E

- `tests/e2e/model_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/model/serve_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Multi-model memory split | — | Planned |
| 2 | Overflow validation | — | Planned |
| 3 | Status shows memory % | — | Planned |
