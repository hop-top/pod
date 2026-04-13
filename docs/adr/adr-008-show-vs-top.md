# ADR-008: `pod show` (Static) vs `pod top` (Live)

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

Resource inspection split into two commands:

- `pod show <name>` — fixed attributes (what you provisioned):
  GPU count, type, memory, provider, image, uptime, cost.
  `--resources` / `-r` for resource-only view.
- `pod top <name>` — live utilization (what's happening now):
  GPU%, VRAM, CPU, memory, disk, network. `--watch` for
  continuous refresh.

## Context

Single command would conflate two different questions:

1. "What did I provision?" → static, fast, cached.
2. "What's being used right now?" → live, SSH/API call.

Splitting follows `kubectl describe` vs `kubectl top` and
`docker inspect` vs `docker stats` conventions.

## Consequences

- `pod show` is instant (reads local state + provider metadata).
- `pod top` requires active SSH/API connection to the pod.
- Both support `--format json` for scripting.
