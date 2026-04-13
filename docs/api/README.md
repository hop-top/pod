# Pod API Reference

Status: Draft. All schemas unstable until 1.0.

## Documents

| Doc | Scope |
|-----|-------|
| [events.md](events.md) | kit/bus events (20 events, 6 domains) |
| [hooks.md](hooks.md) | UHP lifecycle hooks (16 hook points) |
| [sessions.md](sessions.md) | asm + usp session management |
| [workspace.md](workspace.md) | wsm resource registration |
| [tasks.md](tasks.md) | tlc task linking |
| [contracts.md](contracts.md) | eva validation contracts |
| [cli-output.md](cli-output.md) | JSON output schemas (8 schemas) |

## Interop Map

```text
pod ──bus──→ wsm    (workspace events)
pod ──bus──→ tlc    (task link/complete)
pod ──bus──→ asm    (session register/heartbeat)
pod ──uhp──→ hooks  (pre/post lifecycle)
pod ──eva──→ contracts (validate before execute)
pod ──usp──→ daemon (on-pod session tracking)
```

## Stability

These APIs lock at 1.0:

- Event names + payload schemas
- Hook names + context vars
- Session operations + metadata
- CLI JSON output schemas
- Contract format + constraint types

Until then, breaking changes expected between milestones.
