# US-0108 — Serve Model

**ID**: US-0108
**Feature**: Model Management
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md),
[Power-User Dev](../personas/individuals/power-user-dev.md)
**Priority**: P0

## Story

As an AI Researcher, I want to deploy a model on my pod and get
an OpenAI-compatible endpoint so that I can start querying it.

## Acceptance Scenarios

1. **Given** pod is active with 2x H100,
   **When** I run `pod model serve Qwen2.5-Coder-32B`,
   **Then**:
    - Model deployed with template defaults
    - Logs streamed until "Ready"
    - Endpoint URL + API key printed
    - curl/Python snippets printed

2. **Given** pod is active,
   **When** I run `pod model serve Qwen2.5-Coder-32B --no-wait`,
   **Then** deploy starts in background; returns immediately.

3. **Given** a model is already serving on port 8741,
   **When** I deploy a second model,
   **Then** second model auto-assigned next port (8742).

## Tests

### E2E

- `tests/e2e/model_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/model/serve_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Template deploy + snippets | — | Planned |
| 2 | Background deploy | — | Planned |
| 3 | Auto port increment | — | Planned |
