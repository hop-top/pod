# ADR-005: SSH-Native Developer UX

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

Pod builds **six SSH features** into every connection by default:

1. Auto port-forwarding (common ports: Jupyter, TensorBoard, vLLM)
2. Dotfile sync (.bashrc, .vimrc, .tmux.conf)
3. Persistent sessions (tmux auto-attach; work survives disconnects)
4. SSH config management (auto-update `~/.ssh/config`)
5. File sync (push/pull/watch via `pod sync`)
6. VS Code / GUI editor integration (via `pod launch`)

All features configurable via `pod config`.

## Context

SkyPilot provides SSH access but none of these features. Users
manually set up tmux, port forwarding, dotfile sync, and SSH
config every time. This is the primary friction pod eliminates.

## Consequences

- `pod ssh` is never a bare SSH connection — it's a managed
  session with sane defaults.
- Dotfile sync and tmux attach happen on every connect.
- Users can disable any feature via config.
- `pod ssh` auto-creates SSH config entries for the pod.
