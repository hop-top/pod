# ADR-014: Screenshare — View-Only, GUI First

**Status**: Accepted
**Date**: 2026-08-20
**Author**: jadb

---

## Decision

`pod share [name|id]` is the single command group for watching
an agent work on a pod. Two modes, one intent:

| Mode | Flag | Transport |
|------|------|-----------|
| gui (default) | — | Xvfb virtual display → x11vnc → noVNC over SSH forward |
| terminal | `--terminal` | read-only tmux attach (`tmux attach-session -r`) |

Hard constraints:

- **View-only.** Enforced at the protocol level (`x11vnc
  -viewonly`, `tmux -r`), not client UI. Interactive control is
  a future decision, not a mode of this one.
- **No public ports, ever.** The noVNC endpoint binds to
  localhost on the pod and reaches the user exclusively through
  the managed SSH local forward (reaffirms ADR-005).
- **Solo-first.** "Share" means the pod owner watching their own
  agent. Third-party viewers, tokens, and multi-viewer auth are
  post-1.0 (reaffirms ADR-012).

Sessions register as a new `share` type (see
[sessions](../api/sessions.md)); a share session observes a
target session, it never drives one — `session.resume` does not
apply to it.

## Context

Agents increasingly do visible work: driving a browser, running
GUI tools, iterating in a terminal. Pod could deploy the model
and attach the tool, but the user had no way to watch the agent
act. Screenshare closes that loop.

Screenshare is adjacent to, but distinct from, ADR-005's six
built-in SSH features: it is opt-in and on-demand, not something
every connection gets. ADR-008's `show`/`top` static-vs-live
split does not apply — there is no static screenshare — so the
command takes its own verb rather than reusing that pattern.

Resolution follows ADR-011: `pod share` with no name resolves
the active pod; ambiguity errors with guidance.

## Rejected

- Folding into `pod launch` — launch attaches tools that *do*
  work (ADR-007, tool-first signature); share *watches* work
  already happening (pod-first signature). Different verb,
  different subject.
- Public share URLs — violates ADR-005; a screenshare must never
  be reachable without the pod's SSH credentials.
- Separate `pod unshare` — teardown is `pod share --stop`,
  keeping the group flat.

## Consequences

- New `share` session type with `mode` and `target_session`
  metadata; usp tracks the display stack in `display.json`.
- New `pod.share.started` / `pod.share.stopped` events.
- Adapters degrade unevenly: VMs support GUI fully, docker
  depends on the image, ephemeral sandboxes (e2b) are
  terminal-only — `pod share` fails loudly, never silently.
- Config keys `share.mode`, `share.idle-timeout`, `share.port`.
- Transport (VNC vs WebRTC), recording, control handoff, and
  multi-viewer remain open — see
  [OPEN-DECISIONS](OPEN-DECISIONS.md).
