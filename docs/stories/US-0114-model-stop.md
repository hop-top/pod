# US-0114 — Stop Model

**ID**: US-0114
**Feature**: Model Management
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Related Personas**:
[AI Researcher](../personas/individuals/ai-researcher.md)
**Priority**: P0

## Story

As an Infrastructure Specialist, I want to stop one or all models
on a pod so that I can free GPU resources for other work.

## Acceptance Scenarios

1. **Given** model `Qwen2.5-Coder-32B` is serving,
   **When** I run `pod model stop Qwen2.5-Coder-32B`,
   **Then** model stopped; port released.

2. **Given** multiple models are serving,
   **When** I run `pod model stop --all`,
   **Then** all models stopped.

3. **Given** no models are running,
   **When** I run `pod model stop --all`,
   **Then** message: `No models running on active pod.`

## Tests

### E2E

- `tests/e2e/model_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/model/stop_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Stop single model | — | Planned |
| 2 | Stop all models | — | Planned |
| 3 | No models running | — | Planned |
