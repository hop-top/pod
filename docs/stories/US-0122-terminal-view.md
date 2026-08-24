# US-0122 — Terminal View

**ID**: US-0122
**Feature**: SSH & Remote Access
**Persona**: [Power-User Dev](../personas/individuals/power-user-dev.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P2

## Story

As a Power-User Developer, I want to watch my agent's terminal
session read-only so that I can follow its work on pods that
have no GUI stack.

## Acceptance Scenarios

1. **Given** an agent runs in a tmux session on pod `my-rig`,
   **When** I run `pod launch viewer --terminal`,
   **Then** I attach read-only (`tmux attach-session -r`) to
   that session.

2. **Given** I am attached read-only,
   **When** I type into the viewer,
   **Then** no keystrokes reach the agent's session — only
   `detach-client` and `switch-client` bindings respond — and
   my window size does not resize the agent's session.

3. **Given** a pod created without `--computer-use`,
   **When** I run `pod launch viewer --terminal`,
   **Then** the terminal view works — it needs only tmux over
   SSH, no display stack.

4. **Given** no tmux session exists on the pod,
   **When** I run `pod launch viewer --terminal`,
   **Then** error: no session to view; suggests `pod ssh`.

5. **Given** I am attached read-only,
   **When** I try to scroll back through earlier output,
   **Then** copy-mode is unavailable and I see the live tail
   only — a documented tmux limitation, not a pod bug.

## Tests

### Integration

- `internal/cli/computeruse_view_test.go` — `pod launch viewer
  --terminal` through the CLI

### Unit

- `internal/ssh/tmux_test.go` — read-only attach arguments,
  missing-session envelope, name guard, transport failures
- `internal/launch/viewer_test.go` — the terminal branch of the
  viewer launcher

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Read-only tmux attach | `TestTmuxManager_AttachReadOnly_ExistingSession`, `TestViewerTerminalAttachesReadOnly` | Covered |
| 2 | Input and resize not forwarded | `TestTmuxManager_AttachReadOnly_ExistingSession` | Covered |
| 3 | Works without display stack | `TestViewerTerminalWorksWithoutCapability` | Covered |
| 4 | No-session error | `TestTmuxManager_AttachReadOnly_MissingSession`, `TestViewerTerminalMissingSessionPropagatesEnvelope` | Covered |
| 5 | Live tail only, no scrollback | — | Planned |

Scenario 2 is pinned at the flag: `-r` is tmux's alias for
`-f read-only,ignore-size`, so asserting the flag reaches the
server is as far as this repo can enforce it. Both effects are
tmux's to deliver.

Scenario 5 has no test, and cannot have one here: no-copy-mode
for read-only clients is tmux behaviour (tmux #3488), observable
only against a live server.
