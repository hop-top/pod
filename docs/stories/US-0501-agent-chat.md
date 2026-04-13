# US-0501 — Agent Chat

**ID**: US-0501
**Feature**: Agent
**Persona**: [Power-User Dev](../personas/individuals/power-user-dev.md)
**Priority**: P2

## Story

As a Power-User Developer, I want to chat with my deployed model
using a built-in agent so that I can interact without external
tools.

## Acceptance Scenarios

1. **Given** model is serving on pod,
   **When** I run `pod agent my-pod --model Qwen2.5-Coder-32B`,
   **Then** interactive chat session opens.

2. **Given** only one model running,
   **When** I run `pod agent my-pod`,
   **Then** model auto-resolved.

3. **Given** chat session is active,
   **When** I type `/quit`,
   **Then** session exits cleanly.

## Tests

### E2E

- `tests/e2e/agent_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/agent/chat_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Interactive chat | — | Planned |
| 2 | Auto-resolve model | — | Planned |
| 3 | Clean exit | — | Planned |
