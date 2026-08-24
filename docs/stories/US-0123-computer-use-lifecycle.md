# US-0123 — Computer-Use Lifecycle

**ID**: US-0123
**Feature**: SSH & Remote Access
**Persona**: [Power-User Dev](../personas/individuals/power-user-dev.md)
**Related Personas**:
[Product Engineer](../personas/individuals/product-engineer.md)
**Priority**: P2

## Story

As a Power-User Developer, I want the display stack to follow
the pod's own lifecycle so that watching an agent never leaves
stray display processes behind.

## Acceptance Scenarios

1. **Given** pod `my-rig` has computer-use and is running,
   **When** I run `pod stop my-rig`,
   **Then** display stack and SSH forward are torn down with the
   pod; `pod.computer-use.stopped` emitted with reason
   `pod_stopped`.

2. **Given** a display stack is already running on `my-rig`,
   **When** I run `pod start my-rig` again,
   **Then** the existing stack is reused — re-forward only, no
   second `Xvnc`.

3. **Given** a viewer sits idle past
   `computer-use.idle-timeout`,
   **When** I next run `pod start`,
   **Then** the idle stack is torn down;
   `pod.computer-use.stopped` emitted with reason `idle_timeout`.
   Pod has no daemon, so the sweep runs on a verb rather than on a
   timer — an idle viewer survives until something walks past.

4. **Given** the stack was torn down by idle timeout,
   **When** I run `pod start` again,
   **Then** a fresh stack is provisioned rather than the reaped
   one reused, and the view reopens.

5. **Given** pod `my-rig` has computer-use,
   **When** I run `pod show my-rig`,
   **Then** computer-use state and the local view port are
   reported alongside the pod's other fields.

6. **Given** pod `my-rig` has computer-use,
   **When** I run `pod destroy my-rig`,
   **Then** no display processes or forwards survive the pod.

## Tests

### Integration

- `internal/cli/computeruse_test.go` — start/stop/destroy tear the
  stack down with the pod and carry the right stop reason
- `internal/cli/computeruse_surface_test.go` — the full verb
  sequence on the mock adapter, no seam installed
- `internal/cli/computeruse_view_test.go` — `show` reports state
  and the local view port

### Unit

- `internal/cli/computerusedriver_test.go` — driver up/down,
  session clearing, lifecycle events, reuse heartbeat
- `internal/cli/computerusereap_test.go` — the sweep on
  `pod start`, and the production teardown's skip-versus-fail split
- `internal/computeruse/reap_test.go` — reaper selection, record
  retention, and the idle_timeout event
- `internal/computeruse/display_test.go` — stack reuse and
  teardown convergence
- `internal/computeruse/session_test.go` — idle accounting
- `internal/computeruse/events_test.go` — event topics, payloads,
  stop reasons

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test | Status |
|----------|----------|------|--------|
| 1 | Stack stops with the pod | `TestStopTearsDisplayDown`, `TestSSHDriverPublishesLifecycleEvents` | Covered |
| 2 | Idempotent restart | `TestStartTwiceStartsOneStack`, `TestEnsureTwiceStartsOneXvnc`, `TestStartReapplyConverges` | Covered |
| 3 | Idle timeout teardown | `TestReapTearsDownIdleSession`, `TestReapPublishesIdleTimeoutStopped`, `TestStartSweepsIdleViewers`, `TestReapTeardownTearsDownWithIdleReason` | Covered |
| 4 | Restart after idle teardown | `TestStartAfterIdleReapProvisionsFreshStack` | Covered |
| 5 | State reported by `show` | `TestShowReportsComputerUseInTable`, `TestShowReportsViewURLInJSON` | Covered |
| 6 | Destroy leaves nothing behind | `TestDestroyTearsDownAndClearsSession`, `TestSSHDriverDownClearsSession` | Covered |

Where the reaper runs, and why. Pod has no daemon, so nothing
wakes on a timer. `computeruse.Reaper` sweeps the recorded
sessions and `pod start` calls it: that verb is already doing
computer-use work, already tolerates SSH round-trips, and is what
a user runs on returning to a machine whose viewers have been
sitting idle. It sweeps on every start, including on a pod with no
computer-use of its own, because the idle viewer needing reaping
belongs to some other pod (`TestStartSweepsEvenOnAPlainPod`).

Three properties keep that safe to hang off a verb:

- It never reaps what is in use. `Touch` records a heartbeat on
  every reuse, so a just-re-attached session is not idle
  (`TestSSHDriverReuseTouchesSession`,
  `TestReapLeavesLiveSessionAlone`).
- `computer-use.idle-timeout: 0` is off, and sweeps nothing
  (`TestReapDisabledByNonPositiveTimeout`,
  `TestStartDoesNotSweepWhenTimeoutIsZero`).
- It never decides the verb's fate. A failing sweep is a stderr
  note, never the start's error (`TestStartSucceedsWhenSweepFails`,
  `TestSweepNotesStayOffStdout`).

A pod the sweep cannot reach — destroyed, or on an adapter with no
SSH transport — keeps its record for the next sweep rather than
being orphaned (`TestReapSkipKeepsRecord`,
`TestReapTeardownSkipsUnknownPod`,
`TestReapTeardownSkipsPodWithoutATransport`). A teardown that
genuinely failed is reported and also keeps its record
(`TestReapTeardownFailureKeepsRecordAndReports`,
`TestReapTeardownReportsARealFailure`).

Scenario 3's trigger changed premise: "when the timeout elapses"
implied a timer pod does not have. The teardown is real, but it
happens at the next sweep, not at the instant the timeout passes.
