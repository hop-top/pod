# US-0103 — List Pods

**ID**: US-0103
**Feature**: Pod Lifecycle
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Related Personas**:
[AI Researcher](../personas/individuals/ai-researcher.md),
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P0

## Story

As an Infrastructure Specialist, I want to list all pods across
providers so that I have a unified fleet view.

## Acceptance Scenarios

1. **Given** pods exist,
   **When** I run `pod ps`,
   **Then** running pods listed with name, provider, GPUs, status,
   age.

2. **Given** running and stopped pods exist,
   **When** I run `pod ps --all`,
   **Then** all pods listed including stopped.

3. **Given** pods on multiple providers,
   **When** I run `pod ps --provider runpod`,
   **Then** only RunPod pods shown.

4. **Given** pods exist,
   **When** I run `pod ps --format json`,
   **Then** output is valid JSON array.

5. **Given** no pods exist,
   **When** I run `pod ps`,
   **Then** empty table with hint: `No pods. Run pod create to
   get started.`

## Tests

### E2E

- `tests/e2e/lifecycle_test.go::TestE2E_ListAndFilter`


### Unit

- `internal/cli/ps_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | List running pods | `lifecycle_test.go::TestE2E_ListAndFilter` | Done |
| 2 | List all including stopped | — | Planned |
| 3 | Filter by provider | — | Planned |
| 4 | JSON output | — | Planned |
| 5 | Empty state | — | Planned |
