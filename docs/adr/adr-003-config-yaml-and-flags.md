# ADR-003: Flags for Quick, YAML for Complex

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

Pod supports **both CLI flags and YAML spec files** for pod
creation. Flags handle common one-off cases; YAML specs handle
reproducible, version-controlled setups. Flags override YAML
when both are present.

## Context

Three approaches considered:

1. **YAML only** — like SkyPilot's task YAML. Verbose for simple
   "give me a GPU" cases.
2. **Flags only** — no config files. Doesn't support reproducible
   complex setups.
3. **Both** — flags for quick, YAML for complex. Flags override.

## Consequences

- `pod create --gpus H100:2` works for quick one-offs.
- `pod create -f prod.yaml` works for complex setups.
- `pod create -f prod.yaml --gpus H100:4` overrides the YAML's
  GPU spec with the flag value.
- Spec files can include `models:` array for auto-deploy.
