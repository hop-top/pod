# US-0502 — Agent Codebase Context

**ID**: US-0502
**Feature**: Agent
**Persona**: [Power-User Dev](../personas/individuals/power-user-dev.md)
**Priority**: P2

## Story

As a Power-User Developer, I want the built-in agent to have
read-only access to my local codebase so that it can give
context-aware coding help.

## Acceptance Scenarios

1. **Given** model is serving,
   **When** I run
   `pod agent my-pod --model Qwen2.5-Coder-32B --context ./src`,
   **Then** agent indexes `./src` and answers codebase questions.

2. **Given** `--context` not provided,
   **When** I run `pod agent my-pod`,
   **Then** agent works without codebase context (plain chat).

3. **Given** context path does not exist,
   **When** I run `pod agent --context ./nonexistent`,
   **Then** error: path not found.

## Tests

### E2E

- `tests/e2e/agent_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/agent/context_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Context-aware chat | — | Planned |
| 2 | No context fallback | — | Planned |
| 3 | Invalid path error | — | Planned |
