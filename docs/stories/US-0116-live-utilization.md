# US-0116 — Live Utilization

**ID**: US-0116
**Feature**: Monitoring
**Persona**: [Infra Specialist](../personas/individuals/infra-specialist.md)
**Related Personas**:
[AI Researcher](../personas/individuals/ai-researcher.md)
**Priority**: P1

## Story

As an Infrastructure Specialist, I want to see live GPU, CPU,
memory, and disk utilization so that I can identify idle or
overloaded pods.

## Acceptance Scenarios

1. **Given** pod `my-rig` is running,
   **When** I run `pod top my-rig`,
   **Then** snapshot of GPU%, VRAM, CPU, memory, disk, network.

2. **Given** pod `my-rig` is running,
   **When** I run `pod top my-rig --watch`,
   **Then** continuous refresh until Ctrl+C.

3. **Given** pod `my-rig` is running,
   **When** I run `pod top my-rig --gpus-only`,
   **Then** only GPU utilization, VRAM, and temp shown.

## Tests

### E2E

- `tests/e2e/monitoring_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/cli/top_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Snapshot | — | Planned |
| 2 | Watch mode | — | Planned |
| 3 | GPU-only filter | — | Planned |
