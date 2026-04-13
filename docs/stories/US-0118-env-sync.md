# US-0118 — Environment Variable Sync

**ID**: US-0118
**Feature**: SSH & Remote Access
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P1

## Story

As an AI Researcher, I want my HF_TOKEN and API keys synced to
the remote pod so that model downloads and API calls work without
manual key copying.

## Acceptance Scenarios

1. **Given** `env.sync=true` in config and HF_TOKEN set locally,
   **When** I run `pod create --env-sync`,
   **Then** HF_TOKEN available on remote pod.

2. **Given** `env.keys` lists `[HF_TOKEN, WANDB_API_KEY]`,
   **When** env sync runs,
   **Then** only listed keys are synced (not entire env).

3. **Given** env sync is off (default),
   **When** I create a pod without `--env-sync`,
   **Then** no env vars pushed.

## Tests

### E2E

- `tests/e2e/ssh_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/ssh/envsync_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Sync on create | — | Planned |
| 2 | Selective sync | — | Planned |
| 3 | Off by default | — | Planned |
