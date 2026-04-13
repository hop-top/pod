# US-0101 — Create Pod

**ID**: US-0101
**Feature**: Pod Lifecycle
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md),
[Infra Specialist](../personas/individuals/infra-specialist.md),
[Power-User Dev](../personas/individuals/power-user-dev.md)
**Priority**: P0

## Story

As an AI Researcher, I want to provision a GPU pod with one
command so that I can start working without manual cloud console
setup.

## Acceptance Scenarios

1. **Given** pod is configured,
   **When** I run `pod create --provider runpod --gpus H100:2`,
   **Then** a pod is created with:
    - Auto-generated name from configured dict/fmt
    - Correct CUDA toolkit detected and installed
    - vLLM installed (configured build)
    - SSH access ready

2. **Given** pod is configured,
   **When** I run `pod create my-rig --provider lambda --gpus A100:4`,
   **Then** pod is created with explicit name `my-rig`.

3. **Given** pod is configured with a spec file,
   **When** I run `pod create -f specs/multi-gpu.yaml`,
   **Then** pod is created from spec (provider, gpus, storage,
   build all read from YAML).

4. **Given** pod is configured,
   **When** I run `pod create --provider runpod --gpus H100:2
   --storage nfs://10.0.0.5:/models`,
   **Then** NFS share is mounted at `/mnt/models`.

5. **Given** pod is configured,
   **When** I run `pod create --dry-run --provider lambda --gpus H100:8`,
   **Then** output shows what would happen without provisioning.

6. **Given** pod is configured with `pod.name.dict=nato` and
   `pod.name.fmt=%name%-%date%-%provider%`,
   **When** I run `pod create --provider runpod --gpus H100:1`,
   **Then** name follows format (e.g. `bravo-20260413-runpod`).

7. **Given** pod is configured,
   **When** I run `pod create --provider runpod --gpus H100:2
   --env-sync`,
   **Then** configured env vars (HF_TOKEN, etc.) are pushed
   to the remote pod.

8. **Given** pod is configured,
   **When** I run `pod create --vllm-build nightly --gpus H100:2`,
   **Then** nightly vLLM build is installed instead of release.

## Tests

### E2E

- `tests/e2e/lifecycle_test.go::TestE2E_FullLifecycle`
- `tests/e2e/naming_test.go::TestE2E_NamingFormatTokens`


### Unit

- `internal/cli/create_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Basic create w/ auto-name, CUDA, vLLM | `lifecycle_test.go::TestE2E_FullLifecycle` | Done |
| 2 | Explicit name | `lifecycle_test.go::TestE2E_FullLifecycle` | Done |
| 3 | Spec file create | — | Planned |
| 4 | Storage mount | — | Planned |
| 5 | Dry run | — | Planned |
| 6 | Custom naming format | `naming_test.go::TestE2E_NamingFormatTokens` | Done |
| 7 | Env sync | — | Planned |
| 8 | vLLM build selection | — | Planned |
