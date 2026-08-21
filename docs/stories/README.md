# Pod User Stories

User stories organized by feature area, persona, and priority.
Each story defines acceptance criteria and links to test coverage.

## Quick Navigation

### By Feature Area

#### Pod Lifecycle (US-01xx)

- [US-0101 — Create Pod](US-0101-create-pod.md)
- [US-0102 — Destroy Pod](US-0102-destroy-pod.md)
- [US-0103 — List Pods](US-0103-list-pods.md)
- [US-0104 — Start / Stop Pod](US-0104-start-stop-pod.md)
- [US-0105 — Switch Active Pod](US-0105-switch-pod.md)

#### SSH & Remote Access (US-01xx)

- [US-0106 — SSH Connect](US-0106-ssh-connect.md)
- [US-0107 — Execute Remote Command](US-0107-exec-command.md)
- [US-0117 — Persistent Sessions](US-0117-persistent-sessions.md)
- [US-0118 — Environment Variable Sync](US-0118-env-sync.md)
- [US-0121 — GUI Screenshare](US-0121-gui-screenshare.md)
- [US-0122 — Terminal Screenshare](US-0122-terminal-screenshare.md)
- [US-0123 — Screenshare Session Lifecycle](US-0123-screenshare-lifecycle.md)

#### Model Management (US-01xx)

- [US-0108 — Serve Model](US-0108-serve-model.md)
- [US-0109 — Model Templates](US-0109-model-templates.md)
- [US-0110 — Model Memory Split](US-0110-model-memory-split.md)
- [US-0111 — Model Context Scaling](US-0111-model-context-scaling.md)
- [US-0112 — Model Status](US-0112-model-status.md)
- [US-0113 — Model Logs](US-0113-model-logs.md)
- [US-0114 — Stop Model](US-0114-model-stop.md)
- [US-0119 — vLLM Passthrough](US-0119-vllm-passthrough.md)
- [US-0120 — Manual GPU Selection](US-0120-gpu-selection.md)
- [US-0406 — Hardware Validation](US-0406-hardware-validation.md)

#### Monitoring (US-01xx)

- [US-0115 — Resource Inspection](US-0115-resource-inspection.md)
- [US-0116 — Live Utilization](US-0116-live-utilization.md)

#### Developer Tooling (US-02xx)

- [US-0201 — Launch Local Agent](US-0201-launch-local-agent.md)
- [US-0202 — Launch Remote IDE](US-0202-launch-remote-ide.md)
- [US-0203 — Launch Dry Run](US-0203-launch-dry-run.md)
- [US-0204 — Snippet Generation](US-0204-snippet-generation.md)

#### File Sync (US-03xx)

- [US-0301 — File Sync Push](US-0301-file-sync-push.md)
- [US-0302 — File Sync Pull](US-0302-file-sync-pull.md)
- [US-0303 — File Sync Watch](US-0303-file-sync-watch.md)
- [US-0304 — Port Forwarding](US-0304-port-forwarding.md)
- [US-0305 — Auto Port Detection](US-0305-auto-port-detection.md)

#### Configuration (US-04xx)

- [US-0401 — Config Init](US-0401-config-init.md)
- [US-0402 — Config Get / Set](US-0402-config-get-set.md)
- [US-0403 — Config Dict Management](US-0403-config-dict-management.md)
- [US-0404 — Naming Format](US-0404-naming-format.md)
- [US-0405 — Spec File Create](US-0405-spec-file-create.md)
- [US-0407 — vLLM Build Selection](US-0407-vllm-build-selection.md)
- [US-0408 — Storage Management](US-0408-storage-management.md)

#### Agent (US-05xx)

- [US-0501 — Agent Chat](US-0501-agent-chat.md)
- [US-0502 — Agent Codebase Context](US-0502-agent-codebase-context.md)

### By Persona

#### [AI Researcher](../personas/individuals/ai-researcher.md)

- [US-0101](US-0101-create-pod.md),
  [US-0102](US-0102-destroy-pod.md),
  [US-0103](US-0103-list-pods.md),
  [US-0104](US-0104-start-stop-pod.md),
  [US-0105](US-0105-switch-pod.md),
  [US-0106](US-0106-ssh-connect.md),
  [US-0107](US-0107-exec-command.md),
  [US-0108](US-0108-serve-model.md),
  [US-0109](US-0109-model-templates.md),
  [US-0110](US-0110-model-memory-split.md),
  [US-0111](US-0111-model-context-scaling.md),
  [US-0112](US-0112-model-status.md),
  [US-0113](US-0113-model-logs.md),
  [US-0114](US-0114-model-stop.md),
  [US-0115](US-0115-resource-inspection.md),
  [US-0116](US-0116-live-utilization.md),
  [US-0117](US-0117-persistent-sessions.md),
  [US-0118](US-0118-env-sync.md)

#### [Product Engineer](../personas/individuals/product-engineer.md)

- [US-0101](US-0101-create-pod.md),
  [US-0102](US-0102-destroy-pod.md),
  [US-0103](US-0103-list-pods.md),
  [US-0106](US-0106-ssh-connect.md),
  [US-0107](US-0107-exec-command.md),
  [US-0108](US-0108-serve-model.md),
  [US-0109](US-0109-model-templates.md),
  [US-0115](US-0115-resource-inspection.md),
  [US-0117](US-0117-persistent-sessions.md),
  [US-0118](US-0118-env-sync.md),
  [US-0201](US-0201-launch-local-agent.md),
  [US-0202](US-0202-launch-remote-ide.md),
  [US-0203](US-0203-launch-dry-run.md),
  [US-0204](US-0204-snippet-generation.md),
  [US-0301](US-0301-file-sync-push.md),
  [US-0302](US-0302-file-sync-pull.md),
  [US-0303](US-0303-file-sync-watch.md),
  [US-0304](US-0304-port-forwarding.md),
  [US-0305](US-0305-auto-port-detection.md),
  [US-0121](US-0121-gui-screenshare.md),
  [US-0122](US-0122-terminal-screenshare.md),
  [US-0123](US-0123-screenshare-lifecycle.md)

#### [Infra Specialist](../personas/individuals/infra-specialist.md)

- [US-0101](US-0101-create-pod.md),
  [US-0102](US-0102-destroy-pod.md),
  [US-0103](US-0103-list-pods.md),
  [US-0104](US-0104-start-stop-pod.md),
  [US-0105](US-0105-switch-pod.md),
  [US-0112](US-0112-model-status.md),
  [US-0114](US-0114-model-stop.md),
  [US-0115](US-0115-resource-inspection.md),
  [US-0116](US-0116-live-utilization.md),
  [US-0401](US-0401-config-init.md),
  [US-0402](US-0402-config-get-set.md),
  [US-0403](US-0403-config-dict-management.md),
  [US-0404](US-0404-naming-format.md),
  [US-0405](US-0405-spec-file-create.md),
  [US-0406](US-0406-hardware-validation.md),
  [US-0407](US-0407-vllm-build-selection.md),
  [US-0408](US-0408-storage-management.md)

#### [Power-User Dev](../personas/individuals/power-user-dev.md)

- [US-0101](US-0101-create-pod.md),
  [US-0102](US-0102-destroy-pod.md),
  [US-0108](US-0108-serve-model.md),
  [US-0109](US-0109-model-templates.md),
  [US-0110](US-0110-model-memory-split.md),
  [US-0111](US-0111-model-context-scaling.md),
  [US-0119](US-0119-vllm-passthrough.md),
  [US-0120](US-0120-gpu-selection.md),
  [US-0201](US-0201-launch-local-agent.md),
  [US-0203](US-0203-launch-dry-run.md),
  [US-0406](US-0406-hardware-validation.md),
  [US-0501](US-0501-agent-chat.md),
  [US-0502](US-0502-agent-codebase-context.md),
  [US-0121](US-0121-gui-screenshare.md),
  [US-0122](US-0122-terminal-screenshare.md),
  [US-0123](US-0123-screenshare-lifecycle.md)

### By Priority

| P0 (Critical) | P1 (High) | P2 (Future) |
|---|---|---|
| [US-0101](US-0101-create-pod.md) | [US-0104](US-0104-start-stop-pod.md) | [US-0119](US-0119-vllm-passthrough.md) |
| [US-0102](US-0102-destroy-pod.md) | [US-0105](US-0105-switch-pod.md) | [US-0120](US-0120-gpu-selection.md) |
| [US-0103](US-0103-list-pods.md) | [US-0107](US-0107-exec-command.md) | [US-0203](US-0203-launch-dry-run.md) |
| [US-0106](US-0106-ssh-connect.md) | [US-0109](US-0109-model-templates.md) | [US-0303](US-0303-file-sync-watch.md) |
| [US-0108](US-0108-serve-model.md) | [US-0110](US-0110-model-memory-split.md) | [US-0305](US-0305-auto-port-detection.md) |
| [US-0112](US-0112-model-status.md) | [US-0111](US-0111-model-context-scaling.md) | [US-0403](US-0403-config-dict-management.md) |
| [US-0114](US-0114-model-stop.md) | [US-0113](US-0113-model-logs.md) | [US-0404](US-0404-naming-format.md) |
| [US-0117](US-0117-persistent-sessions.md) | [US-0115](US-0115-resource-inspection.md) | [US-0407](US-0407-vllm-build-selection.md) |
| [US-0201](US-0201-launch-local-agent.md) | [US-0116](US-0116-live-utilization.md) | [US-0501](US-0501-agent-chat.md) |
| [US-0406](US-0406-hardware-validation.md) | [US-0118](US-0118-env-sync.md) | [US-0502](US-0502-agent-codebase-context.md) |
| | [US-0121](US-0121-gui-screenshare.md) | [US-0122](US-0122-terminal-screenshare.md) |
| | [US-0202](US-0202-launch-remote-ide.md) | [US-0123](US-0123-screenshare-lifecycle.md) |
| | [US-0204](US-0204-snippet-generation.md) | |
| | [US-0301](US-0301-file-sync-push.md) | |
| | [US-0302](US-0302-file-sync-pull.md) | |
| | [US-0304](US-0304-port-forwarding.md) | |
| | [US-0401](US-0401-config-init.md) | |
| | [US-0402](US-0402-config-get-set.md) | |
| | [US-0405](US-0405-spec-file-create.md) | |
| | [US-0408](US-0408-storage-management.md) | |

## Story Format

Each story follows the tlc convention:

```markdown
# US-XXXX — Title

**ID**: US-XXXX
**Feature**: <feature area>
**Persona**: [Primary](../personas/individuals/<persona>.md)
**Related Personas**: [Others](...) (optional)
**Priority**: P0-P4

## Story
As a [persona], I want to [capability] so that [benefit].

## Acceptance Scenarios
1. **Given** ..., **When** ..., **Then** ...

## Tests
### E2E / ### Unit

## Acceptance Criteria Validation Status
| Scenario | Criteria | Test | Status |
```

## Status Tracking

- **Planned** — story written; no tests yet
- **In Progress** — tests being written
- **Complete** — story + tests exist

## Related Documentation

- [Personas](../personas/README.md) — user archetypes
- [CLI Design](../plans/2026-04-13-cli-design/design.md) — command
  structure and spec
