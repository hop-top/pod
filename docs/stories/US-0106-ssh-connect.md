# US-0106 — SSH Connect

**ID**: US-0106
**Feature**: SSH & Remote Access
**Persona**: [AI Researcher](../personas/individuals/ai-researcher.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P0

## Story

As an AI Researcher, I want to SSH into my pod with dotfile sync,
persistent sessions, and auto port-forwarding so that my remote
environment feels like home.

## Acceptance Scenarios

1. **Given** pod `my-rig` is running,
   **When** I run `pod ssh my-rig`,
   **Then** SSH session opens with:
    - Dotfiles synced (.bashrc, .vimrc, .tmux.conf)
    - tmux session attached (or created)
    - Common ports auto-forwarded

2. **Given** pod `my-rig` is running,
   **When** I run `pod my-rig` (implicit shortcut),
   **Then** same as scenario 1.

3. **Given** pod `my-rig` is running and I disconnect,
   **When** I run `pod ssh my-rig` again,
   **Then** tmux session reattached; work preserved.

4. **Given** pod `my-rig` is running,
   **When** I run `pod ssh my-rig -p 2222 -i ~/.ssh/custom_key`,
   **Then** SSH uses custom port and identity.

5. **Given** `~/.ssh/config` has no entry for `my-rig`,
   **When** I run `pod ssh my-rig`,
   **Then** SSH config entry auto-created for `my-rig`.

## Tests

### E2E

- `tests/e2e/ssh_test.go` — NOT YET IMPLEMENTED


### Unit

- `internal/ssh/connect_test.go` — NOT YET IMPLEMENTED

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Dotfiles + tmux + ports | — | Planned |
| 2 | Implicit shortcut | — | Planned |
| 3 | Session reattach | — | Planned |
| 4 | Custom port/key | — | Planned |
| 5 | SSH config auto-manage | — | Planned |
