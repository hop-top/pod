# US-0403 — Config Dict Management

**ID**: US-0403
**Feature**: Configuration
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Priority**: P2

## Story

As an Infrastructure Specialist, I want to manage name
dictionaries (list, preview, install remote, remove) so that
I can standardize naming across the fleet.

## Acceptance Scenarios

1. **Given** builtin dicts exist,
   **When** I run `pod config dict list`,
   **Then** all builtin + installed dicts listed.

2. **Given** dict `nato` exists,
   **When** I run `pod config dict preview nato --count 5`,
   **Then** 5 sample words shown.

3. **Given** a remote dict URL,
   **When** I run
   `pod config dict add gh:jadb/pod-dicts/cyberpunk.txt`,
   **Then** dict installed; appears in `dict list`.

4. **Given** installed dict `cyberpunk`,
   **When** I run `pod config dict remove cyberpunk`,
   **Then** dict removed.

5. **Given** attempt to remove builtin dict,
   **When** I run `pod config dict remove nato`,
   **Then** error: cannot remove builtin dict.

## Tests

### E2E

- `tests/e2e/config_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/naming/dict_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | List all dicts | — | Planned |
| 2 | Preview samples | — | Planned |
| 3 | Install remote | — | Planned |
| 4 | Remove installed | — | Planned |
| 5 | Protect builtins | — | Planned |
