# ADR-001: "Pod" as Primary Noun

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

The CLI's primary noun is **pod** — not cluster, instance, VM,
or server. All commands and documentation use "pod" as the unit
of compute.

## Context

SkyPilot uses "cluster." Cloud providers use "instance." Docker
uses "container." Users of GPU rental platforms (RunPod, Lambda)
already think in "pods." Choosing a single noun eliminates
cognitive overhead when switching between providers.

## Consequences

- All CLI commands operate on pods: `pod create`, `pod ssh`, etc.
- SkyPilot's "cluster" concept is hidden from the user.
- Provider-specific terminology (instance, VM) never surfaces.
