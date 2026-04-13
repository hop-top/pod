# US-0109 — Model Templates

**ID**: US-0109
**Feature**: Model Management
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Power-User Dev](../personas/individuals/power-user-dev.md)
**Priority**: P1

## Story

As an AI Researcher, I want known models to auto-apply best-tested
vLLM arguments so that I don't research flags for every model.

## Acceptance Scenarios

1. **Given** Qwen2.5-Coder-32B has a template,
   **When** I run `pod model serve Qwen2.5-Coder-32B`,
   **Then** hermes parser and tool-calling flags applied
   automatically.

2. **Given** an unknown model ID,
   **When** I run `pod model serve custom-model-xyz`,
   **Then** model deploys with vLLM defaults; no template error.

3. **Given** a template exists for a model,
   **When** I run `pod model serve Qwen2.5-Coder-32B --
   --disable-frontend-multiprocessing`,
   **Then** explicit flags override template defaults.

## Tests

### E2E

- `tests/e2e/model_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/model/template_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Template auto-apply | — | Planned |
| 2 | Unknown model fallback | — | Planned |
| 3 | Explicit override | — | Planned |
