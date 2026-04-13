# ADR-002: Hybrid SkyPilot Wrapper

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

Pod is a **hybrid wrapper** around SkyPilot. Some commands are
thin wrappers (e.g. `pod ps` → `sky status`). Others add
opinionated abstractions for SSH sessions, model deployment,
port forwarding, and developer tool integration.

## Context

Three approaches considered:

1. **Thin wrapper** — stay close to SkyPilot's model. Low value-
   add; users might as well use `sky` directly.
2. **Opinionated layer** — pod has its own concepts; users never
   see SkyPilot. High maintenance; duplicates SkyPilot's work.
3. **Hybrid** — thin where SkyPilot is fine; opinionated where
   SSH/dev-experience demands it.

## Consequences

- Pod delegates provisioning and cloud orchestration to SkyPilot.
- Pod owns SSH experience, model management, naming, `launch`,
  and developer tooling.
- Users don't need to know SkyPilot exists for common workflows.
- Advanced users can still use SkyPilot directly if needed.
