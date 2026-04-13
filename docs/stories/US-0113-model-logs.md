# US-0113 — Model Logs

**ID**: US-0113
**Feature**: Monitoring
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Priority**: P1

## Story

As an AI Researcher, I want to tail remote model logs with color
so that I can debug OOM errors and performance issues.

## Acceptance Scenarios

1. **Given** model is serving,
   **When** I run `pod model logs Qwen2.5-Coder-32B -f`,
   **Then** logs stream with color until Ctrl+C.

2. **Given** model is serving,
   **When** I run `pod model logs Qwen2.5-Coder-32B` (no -f),
   **Then** last N lines printed and command exits.

3. **Given** model name is invalid,
   **When** I run `pod model logs nonexistent`,
   **Then** error: `model "nonexistent" not found on active pod`.

## Tests

### E2E

- `tests/e2e/model_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/model/logs_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Follow mode | — | Planned |
| 2 | Tail without follow | — | Planned |
| 3 | Invalid model error | — | Planned |
