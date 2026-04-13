# US-0404 — Naming Format

**ID**: US-0404
**Feature**: Configuration
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Priority**: P2

## Story

As an Infrastructure Specialist, I want to define a naming format
using tokens so that all pods follow a consistent convention.

## Acceptance Scenarios

1. **Given** `pod.name.fmt=%name%-%date%-%provider%`,
   **When** I create a pod on RunPod,
   **Then** name follows format (e.g. `bravo-20260413-runpod`).

2. **Given** format uses `%gpu%` token,
   **When** I create with `--gpus H100:2`,
   **Then** `%gpu%` resolves to `h100`.

3. **Given** format uses unknown token `%foo%`,
   **When** I create a pod,
   **Then** `%foo%` passes through as literal.

4. **Given** explicit name provided (`pod create my-rig`),
   **When** I create,
   **Then** format ignored; verbatim name used.

## Tests

### E2E

- `tests/e2e/naming_test.go::TestE2E_NamingWithDict`
- `tests/e2e/naming_test.go::TestE2E_NamingFormatTokens`
- `tests/e2e/naming_test.go::TestE2E_NamingDeterministic`


### Unit

- `internal/naming/format_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Format token resolution | `naming_test.go::TestE2E_NamingFormatTokens` | Done |
| 2 | GPU token | `naming_test.go::TestE2E_NamingFormatTokens` | Done |
| 3 | Unknown token passthrough | `naming_test.go::TestE2E_NamingFormatTokens` | Done |
| 4 | Explicit name overrides | `naming_test.go::TestE2E_NamingWithDict` | Done |
