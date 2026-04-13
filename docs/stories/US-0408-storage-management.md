# US-0408 — Storage Management

**ID**: US-0408
**Feature**: Pod Lifecycle
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Priority**: P1

## Story

As an Infrastructure Specialist, I want to attach persistent
storage (NFS/network) to pods so that large models survive
pod restarts.

## Acceptance Scenarios

1. **Given** NFS share available,
   **When** I run `pod create --storage nfs://10.0.0.5:/models`,
   **Then** share mounted at `/mnt/models`.

2. **Given** pod with storage,
   **When** I run `pod destroy my-rig --keep-storage`,
   **Then** compute destroyed; storage preserved.

3. **Given** pod with storage,
   **When** I run `pod stop my-rig` then `pod start my-rig`,
   **Then** storage still mounted after restart.

## Tests

### E2E

- `tests/e2e/pod_lifecycle_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/storage/mount_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | NFS mount on create | — | Planned |
| 2 | Keep storage on destroy | — | Planned |
| 3 | Persist across restart | — | Planned |
