# US-0402 — Config Get / Set

**ID**: US-0402
**Feature**: Configuration
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Priority**: P1

## Story

As an Infrastructure Specialist, I want to get and set config
values so that I can customize pod behavior.

## Acceptance Scenarios

1. **Given** config exists,
   **When** I run `pod config set pod.name.dict nato`,
   **Then** value saved; subsequent creates use nato dict.

2. **Given** config has `pod.name.dict=nato`,
   **When** I run `pod config get pod.name.dict`,
   **Then** output: `nato`.

3. **Given** config exists,
   **When** I run `pod config list`,
   **Then** all key-value pairs listed.

4. **Given** invalid key,
   **When** I run `pod config set invalid.key value`,
   **Then** error: unknown config key.

## Tests

### E2E

- `tests/e2e/config_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/cli/config_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Set value | — | Planned |
| 2 | Get value | — | Planned |
| 3 | List all | — | Planned |
| 4 | Invalid key error | — | Planned |
