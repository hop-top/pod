# US-0112 — Model Status

**ID**: US-0112
**Feature**: Monitoring
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Related Personas**:
[AI Researcher](../personas/individuals/ai-researcher.md)
**Priority**: P0

## Story

As an Infrastructure Specialist, I want to list running models
with health status so that I can verify the fleet is healthy.

## Acceptance Scenarios

1. **Given** models are serving,
   **When** I run `pod model ps`,
   **Then** table shows model, pod, GPUs, memory %, port, status
   (healthy/unhealthy).

2. **Given** a model's PID is dead but entry exists,
   **When** I run `pod model ps`,
   **Then** status shows `unhealthy`.

3. **Given** a model's `/health` endpoint returns error,
   **When** I run `pod model ps`,
   **Then** status shows `unhealthy`.

4. **Given** no models running,
   **When** I run `pod model ps`,
   **Then** empty table with hint.

## Tests

### E2E

- `tests/e2e/model_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/model/status_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Healthy model listing | — | Planned |
| 2 | Dead PID detection | — | Planned |
| 3 | Health endpoint check | — | Planned |
| 4 | Empty state | — | Planned |
