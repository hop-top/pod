# ADR-004: Configurable Naming System

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

Pod names are **positional optional** (`pod create [name]`).
When omitted, names auto-generate from a configurable dictionary
(`pod.name.dict`) and format string (`pod.name.fmt`).

CLI flags `--dict` and `--fmt` override config per-invocation.

## Context

Three naming approaches considered:

1. **Auto-generated only** — Docker-style. No control.
2. **Required names** — user always names. Friction for quick use.
3. **Positional optional** — auto-generate if omitted; explicit
   name as natural first arg.

## Design

- 20 format tokens: `%name%`, `%date%`, `%provider%`, `%gpu%`,
  `%seq%`, `%rand%`, `%user%`, `%host%`, etc. Every system-known
  value is available.
- 7 built-in dictionaries: docker, nato, sci, celestial, norse,
  elements, pokemon.
- Remote dictionaries installable via URL or `gh:` shorthand.
- Default: `docker` dict, `%name%` format.

## Consequences

- Solo users get memorable names with zero config.
- Teams standardize via `pod config set pod.name.fmt`.
- Fleet naming conventions enforceable across the team.
- Unknown tokens pass through as literals (no errors).
