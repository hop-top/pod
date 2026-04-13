# US-0405 — Spec File Create

**ID**: US-0405
**Feature**: Configuration
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Priority**: P1

## Story

As an Infrastructure Specialist, I want to create pods from YAML
spec files so that provisioning is reproducible and version-
controlled.

## Acceptance Scenarios

1. **Given** a spec file with provider, gpus, image,
   **When** I run `pod create -f specs/prod-h100x8.yaml`,
   **Then** pod created from spec.

2. **Given** spec file and CLI flags both set `--gpus`,
   **When** I create,
   **Then** CLI flag overrides spec file value.

3. **Given** spec file includes `models:` array,
   **When** pod is created,
   **Then** models auto-deployed after pod ready.

## Tests

### E2E

- `tests/e2e/pod_lifecycle_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/spec/loader_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Spec file create | — | Planned |
| 2 | Flag overrides spec | — | Planned |
| 3 | Auto-deploy models | — | Planned |
