# US-0201 — Launch Local Agent

**ID**: US-0201
**Feature**: Developer Tooling
**Persona**: [Product Engineer](../personas/individuals/product-engineer.md)
**Related Personas**:
[Power-User Dev](../personas/individuals/power-user-dev.md)
**Priority**: P0

## Story

As a Product Engineer, I want to launch a local AI coding tool
(Claude Code, Codex, OpenCode) connected to my pod's model with
one command.

## Acceptance Scenarios

1. **Given** model `Qwen2.5-Coder-32B` is serving on `my-rig`,
   **When** I run `pod launch claude --model Qwen2.5-Coder-32B`,
   **Then**:
    - Port forwarded to model endpoint
    - OPENAI_BASE_URL and OPENAI_API_KEY set
    - Claude Code spawned locally

2. **Given** only one model running across all pods,
   **When** I run `pod launch claude`,
   **Then** model and pod auto-resolved.

3. **Given** model runs on two pods,
   **When** I run `pod launch claude --model Qwen2.5-Coder-32B`,
   **Then** error: model found on pods: A, B. Use --pod.

4. **Given** `launch.tool=claude` in config,
   **When** I run `pod launch`,
   **Then** default tool used with auto-resolved model/pod.

5. **Given** any launch,
   **When** I run `pod launch codex -- --model gpt-4.1`,
   **Then** args after `--` passed through to codex.

## Tests

### E2E

- `tests/e2e/launch_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/launch/agent_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Port forward + env + spawn | — | Planned |
| 2 | Auto-resolve single model | — | Planned |
| 3 | Ambiguous pod error | — | Planned |
| 4 | Default tool from config | — | Planned |
| 5 | Passthrough args | — | Planned |
