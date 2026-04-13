# ADR-009: hop.top Family Membership

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

Pod is a standalone tool but a member of the hop.top product
family. It MUST use hop.top packages over custom implementations
and MUST interoperate with sibling tools.

### MUST use (dependencies)

| Package | Purpose |
|---------|---------|
| `kit/cli` | CLI framework |
| `kit/log` | Structured logging |
| `kit/bus` | Event bus |
| `kit/config` | Configuration management |
| `kit/upgrade` | Self-update |
| `kit/uri` | Structured identifier parsing |
| `kit/hdl` | Custom URI scheme registration |
| `hop.top/xrr` | Cross-runtime recorder (test cassettes) |
| `hop.top/ben` | Benchmarking |

### MUST interoperate with (siblings)

| Tool | Integration |
|------|-------------|
| `wsm` | Emit workspace events; register pods as resources |
| `tlc` | Link operations to tasks; flow integration |
| `uhp` | Expose pod lifecycle hooks |
| `usp` | Daemon on pod; cross-tool session resume |
| `asm` | Session tracking from client side |
| `eva` | Validate configs and deploys against contracts |

## Context

hop.top maintains shared infrastructure to avoid duplication
across tools. Pod benefits from battle-tested packages (logging,
config, CLI framework) and interoperates with the workspace/task
ecosystem.

## Consequences

- No custom CLI framework, logger, or config system.
- Pod emits events that wsm/tlc can consume.
- Pod lifecycle hooks work across all UHP-compatible tools.
- usp daemon installed on pods enables session resume.
- xrr cassettes used for integration testing.
