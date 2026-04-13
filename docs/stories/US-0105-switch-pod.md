# US-0105 — Switch Active Pod

**ID**: US-0105
**Feature**: Pod Lifecycle
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Infra Specialist](../personas/individuals/infra-specialist.md)
**Priority**: P1

## Story

As an AI Researcher, I want to switch my active pod context so
that subsequent commands target the correct pod.

## Acceptance Scenarios

1. **Given** pods `alpha` and `bravo` exist,
   **When** I run `pod use bravo`,
   **Then** active pod set to `bravo`.

2. **Given** active pod is `bravo`,
   **When** I run `pod use`,
   **Then** output shows `Active pod: bravo`.

3. **Given** pod `nonexistent` does not exist,
   **When** I run `pod use nonexistent`,
   **Then** error: `pod "nonexistent" not found`.

## Tests

### E2E

- `tests/e2e/lifecycle_test.go::TestE2E_ActivePodSwitching`


### Unit

- `internal/cli/use_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Switch context | `lifecycle_test.go::TestE2E_ActivePodSwitching` | Done |
| 2 | Show current | — | Planned |
| 3 | Invalid pod error | — | Planned |
