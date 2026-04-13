# ADR-010: Command Alias Convention

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

Every command has a **primary verb** (most common Unix/Docker/k8s
convention), **aliases** (natural synonyms), and **short forms**
(first letter of subgroup).

Convention:

- Primary: `ps`, `create`, `destroy`, `ssh`, `exec`
- Aliases: `list`/`ls` for `ps`; `rm`/`del` for `destroy`
- Short: `pod m serve` for `pod model serve`; `pod cfg` for
  `pod config`

## Context

Users come from Docker, kubectl, and Unix backgrounds. Each has
slightly different verb preferences. Supporting aliases means
users don't need to learn new muscle memory.

Primary verbs chosen by frequency in Docker/kubectl/Unix:

- `ps` over `list` (Unix convention; `list`/`ls` aliased)
- `destroy` over `delete` (stronger intent; `rm`/`del` aliased)
- `ssh` over `connect` (direct; `shell`/`connect` aliased)

## Consequences

- Command help shows primary verb; aliases mentioned in docs.
- Short forms use first letter: `m` (model), `cfg` (config),
  `j` (job).
- Implicit shortcut: `pod [name]` opens SSH (like `vagrant ssh`).
