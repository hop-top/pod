# US-0104 — Start / Stop Pod

**ID**: US-0104
**Feature**: Pod Lifecycle
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Infra Specialist](../personas/individuals/infra-specialist.md)
**Priority**: P1

## Story

As an AI Researcher, I want to stop a pod without destroying it
and resume later so that I save costs while preserving state.

## Acceptance Scenarios

1. **Given** pod `my-rig` is running,
   **When** I run `pod stop my-rig`,
   **Then** pod pauses; models stop; state preserved.

2. **Given** pod `my-rig` is stopped,
   **When** I run `pod start my-rig`,
   **Then** pod resumes; SSH available; state intact.

3. **Given** pod `my-rig` is running with models,
   **When** I run `pod stop my-rig`,
   **Then** running models are stopped gracefully first.

4. **Given** pod `my-rig` has a stuck process,
   **When** I run `pod stop my-rig --force`,
   **Then** immediate stop without graceful shutdown.

## Tests

### E2E

- `tests/e2e/pod_lifecycle_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/cli/startstop_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Stop preserves state | — | Planned |
| 2 | Start resumes | — | Planned |
| 3 | Graceful model stop | — | Planned |
| 4 | Force stop | — | Planned |
