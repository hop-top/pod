# ADR-006: Model as Subcommand Group

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

Model management lives under `pod model` as a subcommand group:
`pod model serve`, `pod model ps`, `pod model logs`,
`pod model stop`. Short alias: `pod m`.

## Context

Two approaches considered:

1. **Flat** — `pod serve`, `pod model-status`. Clutters
   top-level namespace.
2. **Grouped** — `pod model serve`. Clean separation; top-level
   stays focused on pod lifecycle and interactive commands.

## Design

- `pod model serve <model-id>` auto-applies best-tested vLLM
  arguments for known models (templates).
- Hardware validation blocks deploys when GPUs insufficient.
- `--wait` (default on) streams logs until model reports Ready.
- `-- <raw-vllm-args>` passthrough for advanced users.
- Auto port assignment; no collisions on multi-model.
- Startup prints endpoint URL, API key, curl/Python snippets.

## Consequences

- Top-level commands are all pod-centric (lifecycle, SSH, tools).
- Model commands are discoverable via `pod model --help`.
- Short alias `pod m serve` available for power users.
