# US-0401 — Config Init

**ID**: US-0401
**Feature**: Configuration
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Priority**: P1

## Story

As an Infrastructure Specialist, I want to initialize pod config
so that defaults are set for my team's conventions.

## Acceptance Scenarios

1. **Given** no config exists,
   **When** I run `pod config init`,
   **Then** config file created with defaults.

2. **Given** config already exists,
   **When** I run `pod config init`,
   **Then** error: config exists. Use `--force` to overwrite.

## Tests

### E2E

- `tests/e2e/config_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/cli/config_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Init with defaults | — | Planned |
| 2 | Exists guard | — | Planned |
