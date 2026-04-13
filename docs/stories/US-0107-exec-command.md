# US-0107 — Execute Remote Command

**ID**: US-0107
**Feature**: SSH & Remote Access
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P1

## Story

As an AI Researcher, I want to run one-off commands on my pod
without starting an interactive session.

## Acceptance Scenarios

1. **Given** pod `my-rig` is running,
   **When** I run `pod exec my-rig "nvidia-smi"`,
   **Then** nvidia-smi output printed to local terminal.

2. **Given** pod `my-rig` is running,
   **When** I run `pod exec my-rig "df -h"`,
   **Then** disk usage shown and command exits.

3. **Given** pod `my-rig` is running,
   **When** I run `pod exec my-rig -t "htop"`,
   **Then** TTY allocated; interactive htop displayed.

## Tests

### E2E

- `tests/e2e/ssh_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/ssh/exec_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | One-off command | — | Planned |
| 2 | Output to stdout | — | Planned |
| 3 | TTY allocation | — | Planned |
