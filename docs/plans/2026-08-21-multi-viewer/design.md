# Multi-Viewer Screenshare

Author: jadb
Date: 2026-08-21
Status: Draft

## Purpose

Today a viewer session lets the pod's owner watch a computer-use
pod's virtual display, read-only, through a forward on their own
machine. This plan asks what it would take for a *second person* —
a teammate, not a second laptop of the same person — to watch the
same pod, and what that costs.

It is a plan to enable a decision, not a decision already made.
Three options are described with honest trade-offs and one is
recommended. Several of the seven questions below cannot be
answered from the code at all; those are named as human decisions
rather than papered over.

Governing prior art: [ADR-014](../../adr/adr-014-screenshare-view-only.md)
lists multi-viewer, control handoff, recording, and transport as
explicitly open; [ADR-012](../../adr/adr-012-solo-first-team-later.md)
says V1 assumes one user per config, no auth, no RBAC, and that
architecture must not *preclude* team features. Nothing here
reverses either. Where a proposal would touch an ADR, it says so
in [ADR impact](#adr-impact).

## What Exists Today

Verified by reading, with file:line, because the shape of the
current record determines how much of it can be reused.

**The session record is per-machine scratch.**
`computeruse.Session` (`internal/computeruse/types.go:116-139`)
carries `LocalPort`, `RemotePort`, `Display`, `ForwardPID`,
`MachineID`, `Secret`, `StartedAt`, `LastSeen`. Three of those —
port, pid, machine — are facts about exactly one computer.
`SessionStore`'s own doc comment argues this deliberately
(`internal/computeruse/session.go:25-41`): "per-machine scratch
describing tunnels that belong to this laptop and die with it",
"one session per pod for a single user (ADR-012)". `Save`
(`session.go:68-85`) enforces one record per `PodID` by
overwriting any existing one.

**There is no person identity anywhere in the record.**
`MachineID` (`internal/computeruse/machine.go:27-36`) is the
hostname, stated in its own comment as "not a security boundary
and is not meant to be unique across the world — only to
distinguish the handful of machines one person uses". It answers
"may I act on this record's pid?" (`machine.go:48-50`), not "who
is watching?".

**The forward is per-machine by construction.**
`OpenTunnel` (`internal/computeruse/viewer.go:51-84`) calls
`conn.Forward(ctx, localPort, stack.WebPort)` — a local port on
the caller's machine onto the pod's noVNC port. `FreeLocalPort`
(`session.go:268-285`) picks it from `computer-use.port` or from
the OS. The forward outlives the command that opened it, which is
why `ForwardPID` is recorded at all (`types.go:124-128`).

**The only gate is reachability plus a connection password.**
Xvnc runs with `-localhost yes -SecurityTypes VncAuth -rfbauth
...` (`internal/computeruse/backend.go:368-375`); noVNC binds
`--listen localhost:<port>` (`backend.go:455-461`). The password
is generated fresh per start from `/dev/urandom`
(`backend.go:361-364`) and is a *connection* gate only — ADR-014
is explicit that no password arrangement makes a session
view-only. `Session.ViewURL` (`types.go:152-162`) puts that
secret in the URL fragment so the owner never types it.

**View-only is server-enforced, and asymmetrically for sharing.**
TigerVNC: `-AcceptKeyEvents=0 -AcceptPointerEvents=0
-AlwaysShared=0` (`backend.go:372-373`). x11vnc: `-viewonly
-forever -shared` (`backend.go:441-443`). Note the asymmetry —
the default backend forbids sharing, the fallback already
permits it. See [Question 6](#q6-what-changes-on-the-pod-side).

**Lifecycle already reaches a real sink.** `pod start` publishes
`pod.computer-use.started` (`internal/cli/computeruse.go:216-219`,
and again for a reused stack at `:166-169`); `pod stop` publishes
`pod.computer-use.stopped` via
`sshDisplayDriver.Down` (`computeruse.go:259-265`), driven from
`internal/cli/stop.go:83` with `ReasonPodStopped`. Sinks are
`FilePublisher` (JSONL, `internal/computeruse/publisher.go:56-106`)
or any `kitdomain.EventPublisher` through `KitPublisher`
(`publisher.go:30-42`), selected by `computer-use.event-log`
(`internal/config/config.go:39-43`). A shared design can observe
that lifecycle rather than inventing its own.

**The verb budget is full.** `MaxTopLevelVerbs: 11` at
`internal/cli/root.go:53`, with 11 verbs registered. A twelfth
fails `Root.Validate()`. ADR-014 records rejecting `pod share`
for exactly this reason.

## The Seven Questions

### Q1: What identifies a viewer?

**Answerable from code: no. This needs a human decision.**

The record has no person identity at all. `MachineID` is a
hostname and disclaims being an identity
(`machine.go:14-25`). Nothing else in `Session` names a human.

Three candidate answers, in ascending cost:

| Identity | What it is | What it buys | What it costs |
|----------|-----------|--------------|---------------|
| **Machine only** | today's `MachineID`, one per viewer machine | nothing new; the field already exists | two people on one machine are one viewer; the same person on two laptops is two |
| **Person only** | an opaque handle the inviter types (`--as alice`) or the SSH principal already used to reach the pod | audit trail reads as people; `pod show` can say who is watching | unverified — a self-asserted string is a label, not a claim. Fine for a trust-first team, useless as a gate |
| **Both** | `(person, machine)` pair | matches reality: one person may watch from two machines, two people may share one | doubles the key; every lookup that is `PodID` today becomes a composite |

The honest observation is that identity here is *labelling*, not
*authentication*, unless something already authenticates the
viewer. One thing does: reaching the pod at all requires the SSH
credentials (ADR-005, and ADR-014's "no public ports, ever").
So the only non-fabricated identity available without new
infrastructure is **whoever holds SSH access to the pod** —
which is a capability, not a name.

Recommendation for the field: carry `(person_label, machine_id)`
where `person_label` is explicitly documented as unverified
metadata for display and audit, never as a gate. Naming it
honestly at the type level is what keeps a later reader from
mistaking it for auth.

### Q2: One forward each, or one shared endpoint?

**Answerable from code: yes, partly.**

The forward is per-machine by construction — `conn.Forward`
binds a local port on the calling machine
(`viewer.go:73`). There is no mechanism today by which a forward
opened on the owner's laptop is reachable from a teammate's
laptop, and creating one would mean binding something to a
non-loopback address, which ADR-014 forbids outright.

So the shape is forced: **each viewer machine opens its own
forward, from its own machine, using its own pod credentials.**
There is no shared endpoint that does not violate no-public-ports.

What is genuinely shared is the thing on the far side: one Xvnc
framebuffer, one noVNC bridge, one pod-local RFB port. Each
viewer's forward is a separate client of that one server. This
is the ordinary VNC multi-client picture, and it is why
[Q6](#q6-what-changes-on-the-pod-side) is where the real change
lands.

Consequence for the record: `LocalPort` and `ForwardPID` stay
**per-viewer**, exactly as they are now. They were never shared
data and this design does not make them so.

### Q3: Who may connect, and how is that authorised?

**Answerable from code: the current answer, yes. The future
answer needs a human decision.**

Today the only gate is: can you reach the owner's forward, and
do you have the fragment-carried password
(`types.go:152-162`). On one machine, "reaching the forward"
means "being a process on that machine" — a loopback-only port
with no ACL.

ADR-012 says no auth and no RBAC in V1. The smallest honest
answer that respects that is:

> **SSH access to the pod is view access.** Pod does not add an
> authorisation system; it inherits the one the transport already
> has.

That is not a weak answer — it is the same boundary ADR-005 and
ADR-014 already draw. A teammate who can `pod ssh` into the pod
can already run anything on it, including reading
`$HOME/.local/state/pod/computer-use/secret`
(`internal/computeruse/display.go:33`). Withholding the *view*
from someone who already has a shell would be theatre.

The corollary, which must be stated plainly rather than
discovered: **there is no way to grant view without granting
shell** under this answer. If a team ever needs "watch but do not
touch the box", that is a genuine new requirement and a genuine
new gate — see the rejected options.

What this answer does *not* cover, and what a human must decide:

- Does an invitation exist as an artifact at all, or is "I gave
  you the pod's SSH access" the whole protocol?
- Is a viewer revocable individually, or only by rotating the
  pod's credentials?

Both are team-track questions. Neither blocks solo.

### Q4: Does view-only hold for every viewer?

**Answerable from code: yes, and the answer is strong.**

Input blocking is server-side and per-server, not per-client:
`-AcceptKeyEvents=0 -AcceptPointerEvents=0` on Xvnc
(`backend.go:372`) and `-viewonly` on x11vnc (`backend.go:442`).
Neither is negotiated per connection. A tenth client gets exactly
what the first one gets: pixels out, nothing in. **View-only
holds for every viewer, including ones this design has not
thought of, and it holds without any per-viewer enforcement
code.** That is the single most valuable property of the current
shape and no option below weakens it.

The terminal view has the same property through a different
mechanism: `tmux attach -r` is `-f read-only,ignore-size`
(ADR-014's terminal-view section), and ADR-014 already notes tmux
natively allows multiple read-only attaches.

**Could control ever be handed over?** Yes, but only by changing
the server's flags, which means restarting Xvnc — the flags are
argv, set once at start (`backend.go:368-375`). So handoff is
*not* a per-viewer toggle under the current transport. It would
require one of:

1. Restarting the RFB server with input accepted, which makes it
   accepted **for every connected client at once**. There is no
   per-client input grant in either backend's flag set. This is
   the honest cost: with VNC, "hand control to Bob" is
   indistinguishable from "hand control to everyone connected".
2. Moving to a transport with per-session roles. ADR-014 already
   names the target if this is ever wanted: m1k1o/neko, ICE-lite
   single-port, server-enforced view-only *roles* — the role
   granularity is precisely what VNC lacks.

That is a strong argument for keeping control handoff coupled to
the transport decision rather than treating it as a follow-on
feature. **Recommendation: do not attempt control handoff on
VNC.** Record it as blocked on the transport decision, which
OPEN-DECISIONS already tracks separately.

### Q5: What happens to other viewers on `pod stop`?

**Answerable from code: yes — today the pod owner's stop is
unconditional and total.**

`pod stop` calls `manageDisplay(..., ReasonPodStopped)`
(`internal/cli/stop.go:83`) → `sshDisplayDriver.Down`
(`internal/cli/computeruse.go:223-271`), which:

1. closes the in-process tunnel or kills the recorded
   `ForwardPID` (`computeruse.go:234-248`);
2. runs the remote teardown, killing the recorded stack pids
   (`computeruse.go:250`);
3. deletes the local session record even if teardown failed
   (`computeruse.go:257`, with the reasoning at `:252-256`);
4. publishes `stopped` (`computeruse.go:259-265`).

Step 2 is the one that matters for teammates: it kills Xvnc and
noVNC on the pod. **Every viewer's session dies, immediately, and
none of them is notified** — there is no notification channel to
them at all. Their forward survives briefly as a tunnel to a
dead port; their browser shows a disconnect.

Note also that step 1 only reaches *this machine's* forward. A
teammate's forward, on their own machine, is a local process the
owner cannot signal — `KillForward` explicitly refuses
non-positive pids and `IsLocal` exists precisely to stop a reader
acting on another machine's pid (`machine.go:38-50`). So after
`pod stop`, a teammate is left holding a live local socat/ssh
process pointed at nothing, until they clean it up themselves.

This is the correct default and should not change: the pod owner
pays for the pod, and a viewer must not be able to keep it alive.
What *should* change, cheaply:

- Emit `stopped` with enough in the payload that a viewer-side
  process watching the event log knows why it went dark. Today
  `StoppedEvent` carries mode, session id, reason, duration
  (`internal/computeruse/events.go:29-35`) — reason is already
  `pod_stopped`, which is exactly the needed signal.
- Have a teammate's viewer clean up its own forward when its
  session record is stale, rather than relying on the owner.

Neither requires a protocol. Both are local hygiene.

### Q6: What changes on the pod side?

**Answerable from code: yes, and this is the crisp one.**

`-AlwaysShared=0` (`internal/computeruse/backend.go:373`) is a
single-viewer setting: with `AlwaysShared` false and
`NeverShared` unset, TigerVNC honours the client's shared flag,
and a client that does not request sharing displaces the existing
one. In practice this means a second viewer can knock the first
off. **This flag, and only this flag, is what makes the default
backend single-viewer.**

The change is one flag: `-AlwaysShared=1`. That forces every
connection to be treated as shared regardless of what the client
asks for, so a second, third, nth viewer joins rather than
evicts.

Two things make this cheaper than it sounds:

1. **The fallback backend already does it.** x11vnc runs with
   `-shared` today (`backend.go:443`). So the two backends
   currently disagree about a user-visible property, and one of
   them already behaves the way multi-viewer needs. Flipping
   TigerVNC makes them agree — this is arguably a defect fix
   independent of multi-viewer.
2. **Nothing else on the pod changes.** The framebuffer, the
   noVNC bridge, the loopback binding, the password, the
   view-only flags, the pid files, the marker, the health probe
   (`xdpyinfo`), and teardown are all indifferent to client
   count. `novncStep` (`backend.go:455-461`) fronts a port, not a
   client.

**What it costs.** Honest list:

- **Bandwidth and CPU on the pod scale with viewer count.** Each
  RFB client gets its own encoded stream. On a GPU pod this is
  noise; on a small instance with four watchers it is not.
  Nothing measures or caps this today and nothing proposed here
  does either — say so rather than implying a limit exists.
- **noVNC/websockify concurrency.** The bridge must handle N
  websocket clients. This is its normal mode, but it is
  unverified on this stack — **flagged as needing a probe, not
  asserted.** A design that assumes it and is wrong loses a
  release cycle.
- **The eviction behaviour disappears.** Today a fresh viewer can
  knock a stale one off. After the flip, a stale client holds its
  slot until the idle sweep or `pod stop`. For a solo user this
  is a small regression in a rare case.
- **The secret becomes a shared secret.** One password per stack
  (`backend.go:361-364`), handed to every viewer. Revoking one
  viewer means restarting the stack, which disconnects all of
  them. There is no per-viewer credential and adding one means
  leaving VncAuth, which Xvnc alone does not offer.

**Terminal view:** no change at all. tmux already permits
multiple read-only attaches; ADR-014 records this and
OPEN-DECISIONS tracks "concurrent terminal attaches" as fine
as-is.

### Q7: What does the session record become?

**Answerable from code: the split is clear; the storage shape is
a human decision.**

Splitting `Session` (`types.go:116-139`) by who the fact belongs
to:

| Field | Belongs to | Why |
|-------|-----------|-----|
| `LocalPort` | **the viewer's machine** | names a socket that exists only there (`viewer.go:73`) |
| `ForwardPID` | **the viewer's machine** | a pid means nothing elsewhere (`machine.go:16-19`) |
| `MachineID` | **the viewer's machine** | it *is* the machine stamp |
| `ID`, `StartedAt`, `LastSeen` | **the viewer** | one per watcher, not per pod |
| `Mode` | **the viewer** | one person may watch gui, another terminal |
| `PodID`, `PodName` | the pod | already shared, already stable |
| `RemotePort`, `Display` | **the stack** | properties of the one framebuffer |
| `Secret` | **the stack** | one password per start (`backend.go:361`) |

The clean statement: **`Session` stays exactly what it is — a
local record of one machine's forward — and nothing is added to
it that a second machine would need to read.** What is shared is
the `Stack` (`types.go:90-106`), which already carries
`Display`, `VNCPort`, `WebPort`, `Secret`, and which is already
read back from the pod's own marker file by the health probe.
The pod is the source of truth for shared facts; local files stay
local. This is the property that lets a teammate's record be
correct without any synchronisation.

The one thing today's store cannot express is **more than one
local session per pod on one machine** — `Save` overwrites by
`PodID` (`session.go:76-84`) and `Get` returns the first match
(`session.go:88-100`). That is fine if each teammate has their
own machine and their own state file, which is the actual
situation. It becomes wrong only if two people share a login,
which is out of scope under ADR-012.

## Options

### Option A: Bring your own forward (recommended)

Each teammate runs pod themselves, against the same pod, with
the pod's SSH credentials. `pod start` opens *their* forward and
writes *their* local session record. Nothing is shared except
the pod.

**Changes required:**

1. `-AlwaysShared=1` on the TigerVNC backend
   (`backend.go:373`), aligning it with x11vnc's existing
   `-shared` (`backend.go:443`).
2. Nothing else, structurally. Optionally: an unverified
   `person_label` on `Session` for display, and a `viewer_count`
   in the `started` payload if that is cheap to observe.

**UX, within the verb budget:** none needed. A teammate uses
`pod start` and `pod launch viewer` exactly as the owner does.
No new verb, no new flag, no new tool. This is the whole reason
it fits.

**Trade-offs:**

- *For:* smallest possible change; view-only holds by
  construction; no public port; no auth system; no new state;
  solo path completely untouched (a solo user's behaviour changes
  only in that a second viewer no longer evicts the first, which
  is an improvement).
- *Against:* "SSH access = view access" is the whole gate, so
  there is no watch-without-shell. No revocation short of
  credential rotation. Requires the teammate to have pod
  installed and configured against the same provider — a real
  onboarding cost that a link would not have.
- *Honest gap:* the teammate needs the pod registered in *their*
  local state to run `pod start` against it. Pod's state is
  local-first with no server (ADR-012). How a pod reference
  travels between two people's local state is **unsolved and not
  solved here** — it may be as simple as a shareable pod
  reference the adapter can resolve, or it may be the real
  substance of the team track.

### Option B: Owner-mediated relay

The owner's machine keeps the single forward and re-serves it to
teammates from their own machine.

**Immediately in tension with the hard rule.** Re-serving means
binding a port to something other than loopback on the owner's
machine. ADR-014's rule is written about the *pod* ("Xvnc uses
`-localhost yes`, noVNC listens on localhost only"), so this is
arguably not a literal violation — but it opens a network-
reachable view onto the pod's display from a laptop, which is
what the rule exists to prevent. **Flagged as violating the
spirit of no-public-ports, and rejected on that basis** unless
someone consciously decides the rule is about the pod only.

Even setting that aside: it makes the owner's laptop a
single-point-of-failure relay for everyone else's view, adds a
listener with no auth in front of a password-in-fragment URL, and
requires the owner's laptop to be awake. The costs are real and
the benefit — teammates need no pod install — is better bought
elsewhere.

### Option C: Defer to a transport change

Do nothing now. Fold multi-viewer into the WebRTC/neko decision
OPEN-DECISIONS already tracks, where per-session roles, control
handoff, and multi-viewer are one coherent design rather than
three.

**Trade-offs:**

- *For:* avoids building multi-viewer twice. Control handoff
  ([Q4](#q4-does-view-only-hold-for-every-viewer)) genuinely
  cannot be done well on VNC, so if handoff is wanted soon, doing
  multi-viewer on VNC first is throwaway work.
- *Against:* the `-AlwaysShared=0`/`-shared` divergence between
  backends is a live inconsistency regardless of transport, and
  leaving it costs nothing to fix. Deferring everything defers a
  one-flag fix along with the hard parts.

### Recommendation

**Option A, split into two independently landable pieces.**

**Piece 1 — make the backends agree.** Flip
`-AlwaysShared=0` → `-AlwaysShared=1` (`backend.go:373`). Justify
it as a consistency fix, not as multi-viewer: x11vnc already
shares (`backend.go:443`), so today the pod behaves differently
depending on which packages its image happens to carry, which is
exactly the kind of image-dependent surprise ADR-014's backend
section works to avoid. Verify noVNC/websockify concurrency by
probing before committing to the flag — this is the one factual
claim in this plan that has not been tested, and probing is
cheaper than a rewrite.

**Piece 2 — decide the team track's identity and distribution
questions**, which are the actual blockers and are not
engineering questions: whether a person label exists, whether
"SSH access = view access" is the accepted gate, and how a pod
reference travels between two people. Piece 1 does not depend on
any of them.

The reason to recommend A over C is that A's first piece is one
flag and a probe, and it makes the product more consistent
whether or not multi-viewer ever ships. The reason to recommend
A over B is the no-public-ports rule, which is worth more than
the onboarding convenience B buys.

Control handoff stays with Option C's reasoning: **blocked on
transport, not scheduled.**

## Solo-First Compliance

ADR-012 requires the solo path not to degrade or get more
complicated. Checked against each option:

- **Option A** adds no verb, no flag, no config key, no prompt,
  no new state file, and no step to any solo workflow. The one
  behavioural change a solo user could notice is that a second
  viewer joins instead of evicting — and only on the TigerVNC
  backend, since x11vnc already behaves that way.
- **Option B** would add a listener and a lifecycle the solo user
  never asked for. Rejected partly on this ground.
- **Option C** changes nothing by definition.

The identity work in [Q1](#q1-what-identifies-a-viewer) is
deliberately kept as unverified metadata precisely so that the
solo path never has to supply it: an empty person label must
behave exactly as today, the same way an empty `MachineID` is
already treated as local (`machine.go:48-50`).

## ADR Impact

Nothing here reverses an accepted decision. Three entries would
need revisiting if any of this lands:

| Where | What changes |
|-------|--------------|
| ADR-014, GUI stack table | The table lists per-backend input-block and loopback flags but not sharing. `-AlwaysShared=0` vs `-shared` is a user-visible divergence the ADR does not record. Add a sharing column, whichever way the flag goes. |
| ADR-014, "Solo-first" constraint | Currently reads "Third-party viewers, tokens, and multi-viewer auth are post-1.0". Option A ships no tokens and no auth, so the constraint survives — but the sentence should say *why* multi-viewer needs neither, rather than leaving a reader to assume it was skipped. |
| OPEN-DECISIONS, "Multi-viewer" | Would move from open to partially closed: the transport-level question is answered (one flag, and the fallback already does it), the identity and distribution questions are not. Its own note already anticipates the answer — "or 'SSH access = view access'". |
| OPEN-DECISIONS, "Control handoff" | Should record that VNC offers no per-client input grant, so handoff is coupled to the transport entry rather than independent of it. That is a sharpening, not a reversal. |

## Open Questions For A Human

Ordered by how much they block.

1. **Is "SSH access = view access" the accepted gate?** If yes,
   Option A is complete as described. If no, everything above
   the transport layer changes and a real auth story is needed —
   which ADR-012 defers out of V1.
2. **How does a pod reference reach a second person's local
   state?** Pod is local-first with no server. This is the real
   substance of the team track and is not answered here.
3. **Does a person label exist at all, or is the machine stamp
   enough?** Affects only display and audit output.
4. **Is per-viewer revocation ever required?** If yes, VncAuth's
   single shared password is disqualifying and the transport
   decision arrives early.
5. **Is there a viewer-count cap?** Nothing measures or limits
   pod-side encoding cost today. "No cap" is a decision, not an
   oversight, and should be recorded as one.

## Verification Notes

Claims in this document are grounded in the files cited. Two
things are **not** verified and are marked as such wherever they
appear:

- noVNC/websockify behaviour with several concurrent websocket
  clients on this stack. Asserted nowhere; flagged as a probe in
  the recommendation.
- The precise displacement semantics of TigerVNC's
  `-AlwaysShared=0` for a client that *does* request sharing.
  The flag is named single-viewer in the task framing and the
  code sets it (`backend.go:373`); the exact interaction with a
  client-requested shared flag should be confirmed against
  Xvnc's own documentation before the flip lands.
