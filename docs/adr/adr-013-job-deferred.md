# ADR-013: Job Subcommand Deferred

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

`pod job` (batch job submission: submit, status, logs, cancel)
is **deferred** to a future phase. The command group is reserved
in the CLI structure but not implemented in V1.

## Context

V1 focuses on interactive workflows: provision, deploy model,
connect tools, monitor. Batch job submission is a distinct
workflow that adds complexity without serving the primary
personas (researcher iterating, engineer coding against models).

## Consequences

- `pod job` namespace reserved; `j` short alias reserved.
- Top-level stays focused on interactive/session work.
- Implementation planned after core lifecycle + model + launch
  are stable.
