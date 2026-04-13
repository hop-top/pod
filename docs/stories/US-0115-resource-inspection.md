# US-0115 — Resource Inspection

**ID**: US-0115
**Feature**: Monitoring
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Infra Specialist](../personas/individuals/infra-specialist.md)
**Priority**: P1

## Story

As an AI Researcher, I want to see what I provisioned (GPU type,
count, VRAM, provider, cost) so that I can verify my pod matches
expectations.

## Acceptance Scenarios

1. **Given** pod `my-rig` exists,
   **When** I run `pod show my-rig`,
   **Then** output shows name, provider, region, GPUs, image,
   storage, vLLM version, status, uptime, cost.

2. **Given** pod `my-rig` exists,
   **When** I run `pod show my-rig -r`,
   **Then** resource-only view: GPUs, CPU, memory, disk, network.

3. **Given** pod `my-rig` exists,
   **When** I run `pod show my-rig --format json`,
   **Then** output is valid JSON.

## Tests

### E2E

- `tests/e2e/pod_lifecycle_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/cli/show_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Full pod detail | — | Planned |
| 2 | Resource-only view | — | Planned |
| 3 | JSON format | — | Planned |
