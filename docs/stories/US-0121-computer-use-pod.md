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
   **Then** pod tells me the local agent cannot draw on the pod's
   display, and names `pod launch viewer` as the way to watch it.
   Only a tool already running on the pod inherits `DISPLAY`.

6. **Given** `my-rig` is the active pod (`pod use my-rig`),
   **When** I run `pod launch viewer` with no pod name,
   **Then** the pod auto-resolves.

7. **Given** local port 6080 is busy,
   **When** I set `computer-use.port` to 6090 and run
   `pod start my-rig`,
   **Then** the forward binds 6090 and the view URL uses it.
   `pod launch viewer` has no `--port`: it opens a forward it did
   not create, so a viewer-time port could not bind anything.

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
- `internal/launch/display_scope_test.go` — the local agent's
  display limitation: the note, and the `DISPLAY` the env must
  never carry

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Capability recorded on create | `TestCreateComputerUseFlag`, `TestCreateComputerUseFromSpecFile` | Covered |
| 2 | Start brings stack + forward up | `TestStartBringsDisplayUp`, `TestEnsureProvisionsFreshStack` | Covered |
| 3 | `show` reports URL, opens nothing | `TestShowReportsComputerUseInTable`, `TestShowReportsViewURLWhenSessionIsLive` | Covered |
| 4 | `launch viewer` opens browser | `TestLaunchViewerOpensBrowser`, `TestViewerGUIOpensBrowser` | Covered |
| 5 | Local agent cannot drive the display, and says so | `TestLocalAgentNotesItCannotDriveTheDisplay`, `TestLocalAgentEnvCarriesNoDisplay`, `TestEveryLocalAgentGetsTheDisplayNote`, `TestLaunchServiceWiresTheDisplayNoteToStderr` | Covered |
| 6 | Auto-resolve active pod | `TestLaunchViewerResolvesActivePod` | Covered |
| 7 | Port pinned by config, not a viewer flag | `TestLaunchViewerRejectsPortFlag`, `TestLaunchHelpOffersNoViewerPort`, `TestE2E_ViewerPortFlagIsRejected` | Covered |
| 8 | Unsupported adapter error | `TestCreateComputerUseRejectedOnE2B`, `TestCreateComputerUseRejectedOnE2BDryRun` | Covered |

Scenario 5 changed premise. The original wording — "the agent
drives the same display the viewer shows" — was not true of a
local agent and could not be made true without running the agent
on the pod. `pod launch claude` spawns `claude` on the user's own
machine, and the framebuffer is on the pod; exporting the pod's
`DISPLAY` into that process would name the *user's* X server, so
the agent would draw on the wrong screen or fail with an error
naming neither machine. The scenario now states the real
behaviour: the launcher refuses to export it and says why.

`Stack.DisplayEnv()` is the single source of the value. The pod's
own start script exports it (`TestStartScriptExportsTheStackDisplay`),
so the one place that sets `DISPLAY` and the one place that reports
it cannot drift; the launcher's note quotes the same value
(`TestStackDisplayEnv` still pins the format).

An agent that genuinely drives the display has to execute on the
pod. Neither `LocalAgentLauncher` nor `RemoteIDELauncher` runs a
tool on the pod with an environment today, so that is a new
launcher shape rather than a missing line — see
[OPEN-DECISIONS](../adr/OPEN-DECISIONS.md).

Scenario 7 changed premise. `--port` was registered, parsed, and
stored into `launch.ViewerOptions.Port`, which nothing read. The
flag is now removed rather than wired: the viewer never provisions
(ADR-014), so it opens a forward `pod start` already created, and
a viewer-time port could only relabel a URL pointing at a port
nothing forwards. `computer-use.port` pins the local port at the
one moment the forward is actually opened.
