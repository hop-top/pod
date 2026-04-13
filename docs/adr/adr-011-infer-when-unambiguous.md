# ADR-011: Infer When Unambiguous

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

Pod auto-resolves context when unambiguous. Error with guidance
when ambiguous.

### Resolution rules

| Context | Unambiguous | Ambiguous |
|---------|-------------|-----------|
| Active pod | `pod use` sets it | Error: run `pod use` |
| Model (no --pod) | 1 pod has it | Error: list pods |
| Model (no --model) | 1 model running | Error: specify --model |
| Provider | 1 configured | Require --provider |
| Default tool | config set | Require tool arg |

## Context

CLI tools that require explicit flags for everything feel
bureaucratic. Tools that guess wrong feel broken. Pod splits
the difference: infer when there's exactly one answer; error
with a helpful message when there are multiple.

## Consequences

- `pod ssh` works if there's an active pod (no name needed).
- `pod launch claude` works if one model runs on one pod.
- `pod launch claude --model qwen` works if qwen runs on
  exactly one pod.
- Ambiguous cases always show the options.
