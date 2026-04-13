# US-0407 — vLLM Build Selection

**ID**: US-0407
**Feature**: Configuration
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Related Personas**:
[AI Researcher](../personas/individuals/ai-researcher.md)
**Priority**: P2

## Story

As an Infrastructure Specialist, I want to choose between vLLM
builds (release, nightly, gpt-oss) so that I can test cutting-
edge features or stay on stable.

## Acceptance Scenarios

1. **Given** default config,
   **When** I create a pod,
   **Then** release build installed.

2. **Given** `--vllm-build nightly` flag,
   **When** I create a pod,
   **Then** nightly build installed.

3. **Given** `vllm.build=gpt-oss` in config,
   **When** I create a pod without flag,
   **Then** gpt-oss build installed.

## Tests

### E2E

- `tests/e2e/pod_lifecycle_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/vllm/build_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Default release | — | Planned |
| 2 | Flag override | — | Planned |
| 3 | Config default | — | Planned |
