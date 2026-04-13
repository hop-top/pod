# US-0202 — Launch Remote IDE

**ID**: US-0202
**Feature**: Developer Tooling
**Persona**: [Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P1

## Story

As a Product Engineer, I want to open a GUI editor (Cursor,
VS Code, JetBrains) connected to my pod's filesystem with one
command.

## Acceptance Scenarios

1. **Given** pod `my-rig` is running,
   **When** I run `pod launch cursor --pod my-rig`,
   **Then**:
    - SSH config entry ensured
    - Remote server binary installed/updated
    - Cursor opens connected to pod filesystem

2. **Given** pod `my-rig` is running,
   **When** I run `pod launch vscode --pod my-rig`,
   **Then** VS Code Remote SSH opens to pod.

3. **Given** pod `my-rig` is running,
   **When** I run `pod launch jetbrains --pod my-rig`,
   **Then** JetBrains Gateway connects to pod.

## Tests

### E2E

- `tests/e2e/launch_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/launch/ide_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Cursor remote | — | Planned |
| 2 | VS Code remote | — | Planned |
| 3 | JetBrains Gateway | — | Planned |
