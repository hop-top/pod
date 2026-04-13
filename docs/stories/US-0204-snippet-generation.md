# US-0204 — Snippet Generation

**ID**: US-0204
**Feature**: Developer Tooling
**Persona**: [Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P1

## Story

As a Product Engineer, I want ready-to-use curl and Python
snippets after a model starts so that I can integrate it into
my application quickly.

## Acceptance Scenarios

1. **Given** model finishes deploying,
   **When** startup completes,
   **Then** output includes:
    - Endpoint URL
    - API key
    - curl snippet with auth header
    - Python snippet using openai client

2. **Given** model serves on non-default port,
   **When** startup completes,
   **Then** snippets use the correct port.

## Tests

### E2E

- `tests/e2e/model_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/model/snippet_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | curl + Python snippets | — | Planned |
| 2 | Correct port in snippets | — | Planned |
