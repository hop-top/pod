# US-0121 — Computer-Use Pod

**ID**: US-0121
**Feature**: SSH & Remote Access
**Persona**: [Power-User Dev](../personas/individuals/power-user-dev.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P1

## Story

As a Power-User Developer, I want a pod that carries a display
my agent can drive so that the agent can do visible work and I
can watch it from my browser without interrupting it.

## Acceptance Scenarios

1. **Given** no pod exists,
   **When** I run `pod create my-rig --gpu H100 --computer-use`,
   **Then** the pod spec records the computer-use capability.

2. **Given** pod `my-rig` was created with computer-use,
   **When** I run `pod start my-rig`,
   **Then** the display stack starts on the pod and the noVNC
   port is SSH-forwarded to localhost.

3. **Given** the display stack is up,
   **When** I run `pod show my-rig`,
   **Then** the output reports `computer-use: on` and the local
   view URL `http://localhost:<port>/vnc.html`, and no browser
   opens.

4. **Given** the display stack is up,
   **When** I run `pod launch viewer`,
   **Then** my browser opens that URL view-only.

5. **Given** the display stack is up,
   **When** I run `pod launch claude`,
   **Then** the agent drives the same display the viewer shows.

6. **Given** `my-rig` is the active pod (`pod use my-rig`),
   **When** I run `pod launch viewer` with no pod name,
   **Then** the pod auto-resolves.

7. **Given** local port 6080 is busy,
   **When** I run `pod launch viewer --port 6090`,
   **Then** the forward binds 6090 and the URL uses it.

8. **Given** an adapter without display support (e.g. an
   ephemeral sandbox),
   **When** I run `pod create --computer-use` on it,
   **Then** error: computer-use not supported on this adapter;
   suggests the terminal view.

## Tests

### Integration

- `internal/cli/computeruse_surface_test.go` — whole lifecycle
  end to end on the mock adapter, no seam installed
- `internal/cli/computeruse_test.go` — start/stop/destroy drive
  the display through a recording driver
- `internal/cli/computeruse_view_test.go` — `show` and
  `pod launch viewer` against a redirected session store

### Unit

- `internal/cli/cli_test.go` — the `--computer-use` create flag
- `internal/cli/computerusedriver_test.go` — SSH driver up/down,
  session records, lifecycle events
- `internal/computeruse/display_test.go` — stack provisioning,
  reuse, health, teardown, start-script security
- `internal/computeruse/session_test.go` — session store round
  trip, view URL, idle accounting
- `internal/computeruse/viewer_test.go` — tunnel capability probe
- `internal/launch/viewer_test.go` — viewer tool registration and
  every refusal path

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Capability recorded on create | `TestCreateComputerUseFlag`, `TestCreateComputerUseFromSpecFile` | Covered |
| 2 | Start brings stack + forward up | `TestStartBringsDisplayUp`, `TestEnsureProvisionsFreshStack` | Covered |
| 3 | `show` reports URL, opens nothing | `TestShowReportsComputerUseInTable`, `TestShowReportsViewURLWhenSessionIsLive` | Covered |
| 4 | `launch viewer` opens browser | `TestLaunchViewerOpensBrowser`, `TestViewerGUIOpensBrowser` | Covered |
| 5 | Agent drives same display | — | Planned |
| 6 | Auto-resolve active pod | `TestLaunchViewerResolvesActivePod` | Covered |
| 7 | `--port` override | — | Planned |
| 8 | Unsupported adapter error | `TestCreateComputerUseRejectedOnE2B`, `TestCreateComputerUseRejectedOnE2BDryRun` | Covered |

Scenario 5 has no test: `Stack.DisplayEnv()` yields the `DISPLAY`
value (`TestStackDisplayEnv`) but no launch path exports it to a
spawned agent yet.

Scenario 7 has no test: `--port` reaches
`launch.ViewerOptions.Port` and stops there — the forwarded port
comes from `computer-use.port` at `pod start`, so the flag is
inert on `pod launch viewer`.
