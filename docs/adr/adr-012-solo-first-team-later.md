# ADR-012: Solo-First, Team-Ready Later

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

Pod targets **solo developers and researchers first**. Team
features (multi-tenancy, shared fleet management, access control)
are designed to be addable later without breaking the solo UX.

## Context

Target personas range from solo AI researchers to infrastructure
specialists managing fleets. Building team features first adds
complexity that slows solo adoption. Building solo-only makes
team features harder to retrofit.

## Consequences

- V1 assumes one user per config. No auth, no RBAC.
- Naming, config, and state are local-first (no server).
- Architecture must not preclude team features: events via
  kit/bus, workspace integration via wsm, task integration
  via tlc.
- Team features are a future track, not a V1 blocker.
