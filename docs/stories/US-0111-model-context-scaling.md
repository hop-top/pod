# US-0111 — Model Context Scaling

**ID**: US-0111
**Feature**: Model Management
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Priority**: P1

## Story

As an AI Researcher, I want to set the context window size when
deploying a model so that it matches my task requirements.

## Acceptance Scenarios

1. **Given** pod has sufficient VRAM,
   **When** I run `pod model serve Qwen2.5-Coder-32B --context 128k`,
   **Then** model deployed with 128k context window.

2. **Given** context requires more VRAM than available,
   **When** I deploy with `--context 128k`,
   **Then** warning printed but deployment proceeds (user's
   choice; may OOM).

## Tests

### E2E

- `tests/e2e/model_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/model/serve_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Context flag applied | — | Planned |
| 2 | VRAM warning | — | Planned |
