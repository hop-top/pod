# US-0102 — Destroy Pod

**ID**: US-0102
**Feature**: Pod Lifecycle
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Infra Specialist](../personas/individuals/infra-specialist.md)
**Priority**: P0

## Story

As an AI Researcher, I want to destroy a pod and clean up all
resources so that I stop incurring costs when done.

## Acceptance Scenarios

1. **Given** pod `my-rig` exists,
   **When** I run `pod destroy my-rig`,
   **Then** confirmation prompt appears; on `y`:
    - Remote instance terminated
    - Local config removed
    - SSH config entry cleaned

2. **Given** pod `my-rig` exists,
   **When** I run `pod destroy my-rig --force`,
   **Then** no confirmation; immediate teardown.

3. **Given** pod `my-rig` has NFS storage,
   **When** I run `pod destroy my-rig --keep-storage`,
   **Then** compute destroyed but storage mount preserved.

4. **Given** pod `my-rig` has running models,
   **When** I run `pod destroy my-rig`,
   **Then** all models stopped before instance termination.

## Tests

### E2E

- `tests/e2e/lifecycle_test.go::TestE2E_FullLifecycle`


### Unit

- `internal/cli/destroy_test.go`

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Destroy with confirmation | `lifecycle_test.go::TestE2E_FullLifecycle` | Done |
| 2 | Force destroy | `destroy_test.go::TestDestroyForceBypassesConfirmGateNonTTY` | Done |
| 3 | Keep storage | — | Planned |
| 4 | Stop models before destroy | — | Planned |
