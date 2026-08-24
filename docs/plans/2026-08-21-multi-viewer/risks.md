# Multi-Viewer Screenshare: Risk Analysis

Author: jadb
Date: 2026-08-21
Status: Draft

## Purpose

The companion to the multi-viewer design, written against it rather
than with it. This document names what a second viewer could break,
what the code does about it today, and what the design has to prove
before anyone writes the first line of it.

Every claim below cites the file and line that carries it. Where a
statement is an inference rather than a read, it says so.

Scope: a second *human* watching a pod the first human owns. Not
control handoff, not recording, not transport replacement — those are
separate open items ([ADR-014](../../adr/adr-014-screenshare-view-only.md)
consequences).

## Reading order for an implementer

1. [What must not regress](#8-what-must-not-regress) — the checklist.
2. Risks R1–R7, each with the proof obligation it puts on the design.
3. [Already weaker than it looks](#9-already-weaker-than-it-looks) —
   three things in today's code that a design assuming "the current
   posture is solid" would build on top of and inherit.

---

## 1. View-only under sharing (R1)

### What could go wrong

View-only stops being a property of the display and becomes a
property of *how a particular viewer arrived*. The moment a design
introduces a second path to the framebuffer — a relay, a second RFB
connection, a re-encoder, a WebRTC bridge — the input block has to be
re-proved on that path. A relay that terminates RFB and re-originates
it is a new client to the server and a new *server* to the viewer,
and the second half has no input block at all unless someone puts one
there.

### What the code does today

Input is refused inside the RFB server, on both backends:

- TigerVNC: `-AcceptKeyEvents=0 -AcceptPointerEvents=0`
  (`internal/computeruse/backend.go:372`).
- x11vnc: `-viewonly` (`internal/computeruse/backend.go:442`).

The long comment above the TigerVNC start script explains why this is
the right knob rather than the password file: TigerVNC has no
`-ViewOnly` parameter, and in an `rfbauth` file the *first* entry is
the full-control password, with a view-only password only ever an
optional second entry — so no arrangement of that file can by itself
deny a client input (`internal/computeruse/backend.go:314-323`). The
x11vnc comment says the same for `-passwdfile`
(`internal/computeruse/backend.go:398-413`). This reasoning is correct
and the design must not weaken it by moving the block anywhere else.

Because the block is in the server, it holds for *every* client that
connects to that server, however many there are. That is the one
property multi-viewer gets for free — and only for designs where every
viewer terminates on that same Xvnc.

`-AlwaysShared=0` (`internal/computeruse/backend.go:373`) is the flag
that does **not** survive sharing. It is a sharing-policy flag, not a
security flag: it says the server should not force every connection to
be shared, leaving the decision to what each client requests. It has
no comment in the source explaining that — the only prose about it is
a transcription of the argv in
`docs/guides/computer-use-showcase.md:120`, which does not say what it
means. The design must state the behaviour explicitly rather than
inherit it silently.

*Inference, not read:* the exact disposition of a second connecting
client under `-AlwaysShared=0` depends on what that client asks for in
its RFB `ClientInit` shared-flag byte, and noVNC's default is not
pinned anywhere in this repo. This has not been tested with two
browsers against one pod. Treat "what happens today when a second
person opens the same URL" as **unknown and untested**, not as
"documented single-viewer behaviour".

### What the design must prove

- P1.1 — For every transport it proposes, name the process that drops
  key and pointer events, and cite its flag. "The viewer is
  read-only" is not an answer; "noVNC does not show a keyboard" is a
  refusal, not an enforcement.
- P1.2 — If a relay or re-encoder is introduced, prove the *viewer-facing*
  half also refuses input, independently of the pod-facing half.
- P1.3 — Empirically determine and record the behaviour of two
  simultaneous clients against `-AlwaysShared=0`: does the second
  connect, does the first get dropped, does noVNC set the shared flag?
  Run it, do not reason about it.
- P1.4 — If the design flips `-AlwaysShared=0` to `1`, state that the
  eviction property is being deliberately removed and say what
  replaces it. Sharing by default means one viewer can no longer tell
  whether they are alone.
- P1.5 — Prove `-viewonly` and `-AcceptKeyEvents=0/-AcceptPointerEvents=0`
  remain on both start paths, with a test that fails if either is
  dropped.

---

## 2. The shared password (R2)

### What could go wrong

The stack has exactly one credential and it is a *stack* credential,
not a *viewer* credential. Handing it to a second person hands them
everything the first person has, permanently, with no way to tell the
two apart afterwards and no way to withdraw one without withdrawing
both.

### What the code does today

One password per stack, generated on the pod at start:
`head -c 18 /dev/urandom | base64 | cut -c1-8`
(`internal/computeruse/backend.go:361-364`, and the x11vnc twin at
`internal/computeruse/backend.go:423-426`). Note the width: **8
base64 characters**. It is written to `SecretFile` mode 600
(`internal/computeruse/display.go:33`,
`internal/computeruse/backend.go:364`), read back by the health probe
(`internal/computeruse/display.go:335-337`), carried in
`Stack.Secret` (`internal/computeruse/types.go:102`) and copied into
`Session.Secret` (`internal/computeruse/types.go:136`).

`ViewURL` embeds it in the URL fragment
(`internal/computeruse/types.go:160-161`). The comment gives the
reason — a fragment is not sent to the server, so it stays out of
request logs and `Referer` headers
(`internal/computeruse/types.go:149-151`) — and that reasoning is
sound *for the HTTP hop*. It is not a defence against any of the ways
a URL travels between two humans.

Ways the secret leaks once it must reach a second person, all of which
bypass the fragment property entirely:

| Path | Why the fragment does not help |
|---|---|
| Pasted into chat/email/ticket | The whole URL travels as text, fragment included. |
| The owner's own terminal scrollback | `noteDisplay` prints the full URL, password and all, on every `pod start` (`internal/cli/computeruse.go:455`, printing via `cmd.PrintErrf` at `internal/cli/computeruse.go:394-396`). |
| `pod show` output | The same URL is rendered in the detail table (`internal/cli/output.go:127-128`) and serialised into JSON/YAML as `view_url` (`internal/cli/output.go:38`). Anything that captures `pod show --format json` captures the password. |
| Shoulder / screen-share-of-a-screen-share | The URL is in the browser address bar of the very framebuffer being shared, if the owner ever opens the viewer on the pod's own display. |
| Local state file | `Session.Secret` is persisted to disk (`internal/computeruse/types.go:136`); the file is mode 600 (`internal/computeruse/session.go:244`) but is plain JSON and is explicitly designed to be "inspectable and deletable by hand" (`internal/computeruse/session.go:38-41`). |

Is VncAuth capable of per-viewer credentials? **No, not in the sense
the design will want.** Read from the code's own account of the two
password-file formats, which was verified against the tools rather
than assumed: TigerVNC's `rfbauth` file has one full-control entry
first and at most one optional view-only entry second
(`internal/computeruse/backend.go:315-319`); x11vnc's `-passwdfile` is
the same shape, with view-only passwords only after
`__BEGIN_VIEWONLY__`
(`internal/computeruse/backend.go:403-407`, restated in
`docs/adr/adr-014-screenshare-view-only.md:151-159`). So the format
tops out at *two* credentials with *fixed roles*, not N credentials
per viewer. VncAuth gives you a shared secret and a challenge-response
over it; it does not give you an identity, so even two passwords
cannot answer "which of my three teammates is connected".

That means per-viewer credentials cannot live at the VncAuth layer at
all. They have to live in a layer in front of it — which is a new
authenticating component, which is a new thing to get right, and which
ADR-012's "no auth, no RBAC"
(`docs/adr/adr-012-solo-first-team-later.md:24`) says does not exist
in this product yet.

### What the design must prove

- P2.1 — Name the credential layer. If it is not VncAuth, say what
  process authenticates, what it authenticates *against*, and where
  that store lives (it cannot be the pod: the pod has no user model).
- P2.2 — Show a revocation story for one credential that does not
  restart the stack. If there is none, say so plainly in the design
  rather than leaving it to be discovered.
- P2.3 — Address the 8-character password
  (`internal/computeruse/backend.go:362`). Under solo-first that
  length is defensible because the only route to the port is the
  owner's own forward. A design that widens who can reach the port
  must re-justify the length or widen it.
- P2.4 — Say what happens to the four print paths above. A design that
  adds viewers without changing `noteDisplay` and `pod show` has
  quietly made a team credential appear in every `pod show --format json`.
- P2.5 — If the answer is "one shared link, like a meeting URL", say
  that explicitly and accept its consequences (no attribution, no
  selective revocation) as a written decision, not as a gap.

---

## 3. No public ports (R3)

### What could go wrong

Every sharing design has gravity toward a reachable endpoint, because
"the other person's browser must reach something" is easiest to solve
by making something reachable. ADR-014 forbids it in three places: the
hard constraint (`docs/adr/adr-014-screenshare-view-only.md:51-53`),
the rejection of public view URLs
(`docs/adr/adr-014-screenshare-view-only.md:271-272`), and the
rejection of E2B's GUI support specifically *because* its live view is
E2B-hosted and internet-reachable
(`docs/adr/adr-014-screenshare-view-only.md:285-287`). That last one
matters most: it is a precedent where a working feature was refused on
exactly this ground.

### What the code does today

Two loopback binds on the pod:

- `Xvnc ... -localhost yes` (`internal/computeruse/backend.go:370`).
- `novnc_proxy --vnc localhost:N --listen localhost:M`
  (`internal/computeruse/backend.go:457`).

The comment at `internal/computeruse/backend.go:325-327` calls this
"the no-public-ports rule made mechanical". On the pod, it is.

### Which approaches violate the rule

| Approach | Verdict |
|---|---|
| Bind noVNC or Xvnc to `0.0.0.0` | Direct violation of `backend.go:370` and `:457` and of the ADR text. |
| Publish the container port / add a security group rule | Same violation, one layer out. |
| Relay service (owner's pod → hosted relay → teammate) | Violates the rule *and* adds a third party in the plaintext path unless the relay is end-to-end encrypted and cannot decrypt. This is what E2B was rejected for. |
| Tunnel service (ngrok/cloudflared/tailscale funnel) | Violates it: a public hostname resolves to the display. |
| WebRTC with third-party STUN | STUN alone leaks only candidate addresses, not frames — but it still requires a signalling channel and produces a peer-reachable endpoint. The rule is about reachability, not about who sees pixels. |
| WebRTC with third-party TURN | Full relay of media through a third party. Same verdict as a relay. |

### The honest alternatives

Two shapes survive the rule as written, and both put work on the
second person:

1. **The teammate runs `pod` too, with their own credentials to the
   pod.** They open their own forward and their own viewer. Nothing
   about the pod-side posture changes; what changes is that the pod's
   SSH credentials are now held by two people, which is a decision
   about the *pod*, not about the display. Note `CanTunnel` gates on
   the transport's forwarding capability
   (`internal/computeruse/viewer.go:30-32`), so a second machine with
   the same connector inherits the same capability check.
2. **The owner re-shares their own screen** through whatever
   conferencing tool they already use. Zero new surface in `pod`; the
   viewer is a picture of a picture. This is the option a design
   should have to explicitly argue against rather than skip.

A third shape is *changing the rule*: amending ADR-014 with a
superseding decision. That is legitimate — ADRs are amendable — but it
must be done in the open, as an ADR, not implied by a design plan.

### What the design must prove

- P3.1 — Show the listen address of every socket the design introduces,
  on both machines.
- P3.2 — If any endpoint is reachable by a host that is not the owner's
  or the teammate's, the design must either drop that approach or ship
  a superseding ADR. It may not simply not mention it.
- P3.3 — If a third party is in the path, prove it cannot decrypt the
  frames, and say who operates it.
- P3.4 — Argue explicitly against alternative 2 above. "Just use the
  conferencing tool you already have" is the baseline every design here
  has to beat.

---

## 4. Revocation and teardown (R4)

### What could go wrong

Teardown today is all-or-nothing, and there is no concept of "a
viewer" separable from "the stack". A second viewer therefore has
exactly two states: watching, or watching until the owner destroys the
whole display for everyone. There is no kick.

### What the code does today

`Down` tears down everything in one pass
(`internal/cli/computeruse.go:223-271`): it closes or kills the
forward (`internal/cli/computeruse.go:234-248`), tears down the remote
stack (`internal/cli/computeruse.go:250`), and deletes the local
session record (`internal/cli/computeruse.go:257`).

The remote teardown kills every recorded pid and removes the marker
*and the secret file*
(`internal/computeruse/display.go:358-377`, with `SecretFile` in the
`rm` list at `:370`). So the credential does die with the stack — that
is the only revocation that exists, and its granularity is "the whole
display".

The reaper is the other teardown path and has the same granularity: it
tears down a *session*, and a session is a pod's tunnel
(`internal/computeruse/reap.go:90-115`). It also does not run on a
timer — pod has no daemon, so the sweep is opportunistic, hung off a
verb that happens to walk past
(`internal/computeruse/reap.go:10-14`,
`docs/adr/adr-014-screenshare-view-only.md:303-305`). A second viewer
that should have been reaped at 30 minutes stays connected until
someone runs a pod verb. Under solo-first that is a latency annoyance;
with a second human watching it is a control failure.

There is no state that could support kicking one viewer. The session
store keeps **one session per pod**, by design and by assertion:
`Save` replaces any existing record for the same pod
(`internal/computeruse/session.go:76-84`), with the rationale spelled
out at `internal/computeruse/session.go:64-67` and the invariant
pinned by a test (`internal/computeruse/session_test.go:79`). `Get`
returns the single record for a pod
(`internal/computeruse/session.go:88-100`) and `Delete` removes by pod
id (`internal/computeruse/session.go:136-146`). Every lookup in the
store is keyed by `PodID`, never by viewer.

So the state required to revoke one viewer is: a viewer identity,
persisted per viewer rather than per pod; a mapping from that identity
to a live connection; and something able to close that one connection.
`pod` has none of the three, and the store's key is the wrong shape
for the first.

Worth noting the asymmetry the design will hit: a *credential* can be
revoked (rewrite the password file, restart the server — which drops
everyone), but a *connection* cannot, because nothing holds a handle
to it. Killing the forward
(`internal/computeruse/tunnelpid.go:59-78`) kills the owner's own
tunnel, which is the wrong end.

### What the design must prove

- P4.1 — Say what happens to viewer 2 on `pod stop`, `pod destroy`, and
  an idle reap, for each of those three separately.
- P4.2 — If it claims a kick, name the state that makes it possible and
  where it lives — it cannot be `SessionStore` as keyed today
  (`internal/computeruse/session.go:76-84`).
- P4.3 — If there is no kick, say so as a stated limitation in the
  design's own words, the way ADR-014 states the pod-side exec limits
  (`docs/adr/adr-014-screenshare-view-only.md:238-249`). An unstated
  gap is worse than a stated one.
- P4.4 — Address idle reaping for a viewer who is not the owner. The
  sweep is opportunistic and the timeout can be disabled with `0`
  (`internal/computeruse/session.go:179-184`). A teammate's access
  should probably not depend on the owner remembering to run a verb.
- P4.5 — Say whether viewer 2's watching counts as a heartbeat.
  `Touch` is called on stack reuse
  (`internal/cli/computeruse.go:157-159`); if a teammate's activity
  keeps the session alive, they can hold a display open indefinitely
  against an idle policy the owner set.

---

## 5. Audit (R5)

### What could go wrong

For a shared session the question is "who watched my machine, and
when". The current payload cannot answer either half. It records that
*a* session started, not who was in it, and it fires on the owner's
lifecycle actions rather than on anyone's attachment.

### What the code does today

Two topics, `pod.computer-use.started` and `pod.computer-use.stopped`
(`internal/computeruse/events.go:14-17`), with these payloads:

- `StartedEvent`: `mode`, `session_id`, `local_port`
  (`internal/computeruse/events.go:23-27`).
- `StoppedEvent`: `mode`, `session_id`, `reason`, `duration_seconds`
  (`internal/computeruse/events.go:30-35`).

The envelope adds `event`, `timestamp`, `pod_name`, `pod_id`
(`docs/api/events.md:14-22`, with the computer-use examples at
`docs/api/events.md:369-408`).

What the payload lacks for a shared session:

| Needed to answer | Present? |
|---|---|
| Who — a viewer identity | No. Nothing in `StartedEvent` names a human (`events.go:23-27`). `Session` carries `MachineID` (`types.go:132`) but it is a hostname, explicitly "not a security boundary and not meant to be unique across the world" (`machine.go:22-24`) — it identifies a laptop, not a person, and is trivially settable. |
| When they attached | No. The event fires when the *owner* runs `pod start` (`internal/cli/computeruse.go:216-219`), and again on reuse (`internal/cli/computeruse.go:166-169`) — both are owner actions. Nothing fires when a browser connects to noVNC or when an RFB client attaches. |
| When they detached | No. `stopped` fires on teardown or reap (`internal/cli/computeruse.go:260-264`, `internal/computeruse/reap.go:104-107`), not on disconnect. |
| How many were watching | No. There is no viewer count anywhere in the payload or the store. |
| Whether they could have sent input | No. Neither payload records the backend or the view-only flags. An audit log that cannot show the session was view-only cannot prove it afterwards. |

There is also a delivery weakness the design should not lean on. Events
are best-effort by construction: `Publish` tolerates a nil publisher
(`internal/computeruse/events.go:60-62`, with the typed-nil handling at
`:78-89`), every call site discards the error with `_ =`
(`internal/cli/computeruse.go:166`, `:216`, `:260`;
`internal/computeruse/reap.go:104`), and the comment states the policy
outright — a publish failure never unwinds the work that triggered it
(`internal/computeruse/events.go:50-53`). That is correct for
telemetry and *wrong for audit*. An audit trail that is allowed to
silently not exist is not an audit trail. Compounding it, the only
shipped sink is a local JSONL file the owner can edit
(`internal/computeruse/publisher.go:56-58`, `:94-96`), and it is off
unless a config key names a path
(`internal/cli/computeruse.go:473-479`).

### What the design must prove

- P5.1 — Define an attach/detach event distinct from stack lifecycle,
  and say what emits it. Nothing in the pod-side stack reports RFB
  connections today; if the design needs that, it needs a new source
  (noVNC logs, an RFB-aware proxy, or polling), which is new machinery
  to justify.
- P5.2 — Define the viewer identity field and say what makes it
  trustworthy. `MachineID` is not it (`machine.go:22-24`).
- P5.3 — Say whether audit events may be dropped. If not, the
  best-effort policy at `events.go:50-53` and the `_ =` at every call
  site have to change, and that change needs to be named as such.
- P5.4 — Say where the audit log lives such that the person being
  audited about is not also the person who can edit it.
- P5.5 — Record the enforcement facts (backend, view-only flags) in the
  event, so "it was view-only" is provable after the fact rather than
  assumed.

---

## 6. Blast radius and `--no-sandbox` (R6)

### What could go wrong

The pod runs Chromium with `--no-sandbox`
(`examples/showcase/run-chromium.sh:62`,
`examples/showcase/news-assistant.sh:222`), which the showcase README
correctly calls "a real security cost rather than a stylistic choice"
(`examples/showcase/README.md:267-269`). The measured reason is that
the sandbox needs both the setuid helper and permission to create
namespaces, and Docker's default seccomp profile denies the latter;
`pod create` has no `docker.security-opt` key to pass
`--security-opt seccomp=unconfined`, so the flag is forced
(`examples/showcase/README.md:277-286`). The stated cost: renderers
lose privilege separation, so a compromise from a hostile page gets
the browser process's access to the container
(`examples/showcase/README.md:288-292`).

The tempting-but-wrong conclusion is that a second viewer makes this
worse. Be precise.

### The precise answer

**Watching is orthogonal to `--no-sandbox`.** The exposure is a
property of the *pod-side* browser and the pages it visits. A viewer —
first, second, or tenth — receives framebuffer updates and, under the
input block (`backend.go:372`, `:442`), sends nothing back. A viewer
cannot navigate the browser to a hostile page, so a viewer cannot
trigger the exposure. Nothing about adding a second observer changes
the browser's privilege boundary.

Three ways that orthogonality breaks, all of which are the design's
problem and none of which are "watching":

1. **If any viewer gains input.** Then a viewer *can* navigate the
   browser, and every guarantee in the `--no-sandbox` section becomes
   the second person's to hold. This is R1 wearing a different hat: it
   is the reason R1 is the most serious risk on this list, not merely
   the first.
2. **If sharing widens who chooses the URLs.** The README's own line
   is that `--no-sandbox` is fine for a demo browsing known news sites
   and "**not** fine for arbitrary or untrusted URLs"
   (`examples/showcase/README.md:292-293`). If a teammate can request
   what the pod visits — through any channel, including out-of-band
   over chat — the trust assumption that made `--no-sandbox` tolerable
   no longer holds. That is a governance change, not a display change,
   and the design should say whether it makes one.
3. **In the other direction: what the viewer sees.** This one is real
   and easy to miss because it is not about the pod's security at all.
   A second viewer sees *everything* on that framebuffer — every tab,
   every logged-in session, every credential the agent types, every
   notification that pops. There is no window picker and no region
   crop; the unit of sharing is the whole X display
   (`internal/computeruse/types.go:123` — a session names a display
   number, not a window). Under solo-first that was fine because the
   watcher was the owner. It is the single largest *new* exposure in
   multi-viewer, and it is an exposure of the owner to the viewer
   rather than of the pod to the world.

### What the design must prove

- P6.1 — State that watching does not change the browser's privilege
  boundary, so nobody later "fixes" a non-problem.
- P6.2 — Prove no viewer path grants input (this is P1.1–P1.2; the
  `--no-sandbox` posture is what makes failing it expensive).
- P6.3 — Say whether a teammate can influence what the pod browses. If
  yes, revisit `--no-sandbox` — or say why it still holds.
- P6.4 — Address whole-display exposure. Either accept it explicitly
  ("sharing a pod means sharing everything on its screen, including
  credentials the agent handles") or specify the cropping/blanking
  mechanism. Silence is not acceptance.

---

## 7. State and concurrency under two viewers (R7)

### What could go wrong

The local session model assumes one viewer and encodes that assumption
in several places that a multi-viewer design will silently trip over.

### What the code does today

- **One session per pod, enforced.** `Save` replaces the record for
  the same pod (`internal/computeruse/session.go:76-84`); the
  rationale cites ADR-012 explicitly
  (`internal/computeruse/session.go:30-35`). A second viewer's record
  would overwrite the first's, silently taking `LocalPort`,
  `ForwardPID`, and `MachineID` with it — meaning `Down` would kill
  the *wrong* forward (`internal/cli/computeruse.go:237-247`).
- **`Get` is keyed by pod, not viewer**
  (`internal/computeruse/session.go:88-100`), so `pod show`'s URL
  (`internal/cli/show.go:56-68`) is whichever viewer wrote last.
- **`Touch` updates every matching record and reports success if any
  matched** (`internal/computeruse/session.go:151-169`) — harmless with
  one record, ambiguous with several.
- **Machine stamping already anticipates this shape but only
  halfway.** `IsLocal` distinguishes a record this machine may act on
  from one it may only report
  (`internal/computeruse/machine.go:38-49`), and the comment is
  explicit that killing a remote record's pid here would signal an
  unrelated process (`machine.go:41-43`). That is exactly the right
  instinct — but a record with an *empty* `MachineID` is treated as
  local (`machine.go:48-49`), which is correct for legacy records and
  wrong the moment records can come from elsewhere.

### What the design must prove

- P7.1 — Say whether the store's key changes. If it does, `Save`,
  `Get`, `Delete`, `Touch`, and `IdleSince` all change with it, and
  `session_test.go:79` will have to be rewritten — which is a
  requirement being changed, not a test being fixed. It must be
  re-argued, not silently updated.
- P7.2 — Prove `Down` kills only the forward it opened
  (`internal/cli/computeruse.go:234-248`) under a multi-record store.
- P7.3 — Say what `pod show` reports when several viewers exist
  (`internal/cli/show.go:56-68`).
- P7.4 — Revisit the empty-`MachineID`-is-local default
  (`machine.go:48-49`) if records can originate off this machine.

---

## 8. What must not regress

A reviewer should be able to check each of these against the diff in
one pass. Each is a guarantee that exists today, with the line that
enforces it.

| # | Guarantee | Enforced at |
|---|---|---|
| G1 | Xvnc drops key and pointer events | `internal/computeruse/backend.go:372` |
| G2 | x11vnc is `-viewonly` | `internal/computeruse/backend.go:442` |
| G3 | RFB binds loopback on the pod (`-localhost yes`) | `internal/computeruse/backend.go:370` |
| G4 | x11vnc binds loopback (`-localhost`) | `internal/computeruse/backend.go:441` |
| G5 | noVNC binds loopback on the pod (`--listen localhost:`) | `internal/computeruse/backend.go:457` |
| G6 | The password never appears as an argv word on the pod (`-passwdfile`, not `-storepasswd`) | `internal/computeruse/backend.go:442`, rationale at `:408-413` |
| G7 | Secret file is mode 600 on the pod | `internal/computeruse/backend.go:364`, `:426` |
| G8 | Secret is generated fresh per stack start, on the pod | `internal/computeruse/backend.go:361-363`, `:423-425` |
| G9 | Teardown removes the secret file | `internal/computeruse/display.go:370` |
| G10 | The password rides in the URL fragment, never the query | `internal/computeruse/types.go:160-161` |
| G11 | Local session state is written mode 600, atomically | `internal/computeruse/session.go:244`, `:248` |
| G12 | A transport that cannot forward gets no display started | `internal/cli/computeruse.go:138-142`, gate at `internal/computeruse/viewer.go:30-32` |
| G13 | A forward with no addressable pid is never signalled (fail-closed) | `internal/computeruse/tunnelpid.go:60-63` |
| G14 | `pod show` stays read-only — reports the URL, never opens it | `internal/cli/show.go:50-53` |
| G15 | Idle timeout `0` disables the sweep rather than reaping everything | `internal/computeruse/session.go:179-184` |
| G16 | Teardown converges on "nothing running" even against a stack it did not start | `internal/computeruse/display.go:350-377` |
| G17 | E2B stays terminal-only, on no-public-ports grounds | `docs/adr/adr-014-screenshare-view-only.md:285-287` |
| G18 | Events never unwind the operation that emitted them | `internal/computeruse/events.go:50-66` — **note:** keeping this is correct for telemetry and incompatible with audit (see R5/P5.3); if the design changes it, that is deliberate, not a regression |

---

## 9. Already weaker than it looks

Three things found in the current code that a design assuming a solid
starting posture would inherit without noticing. All three are
defensible under solo-first; none survives a second person unexamined.

### W1 — The docker adapter's local forward binds all interfaces

`internal/adapter/docker/connector.go:105-115` runs:

```text
socat TCP-LISTEN:<localPort>,fork,reuseaddr EXEC:'docker exec -i <id> socat STDIO TCP:localhost\:<remote>'
```

`TCP-LISTEN:<port>` with no `bind=` option listens on the wildcard
address. Verified empirically rather than inferred: running that
address form and inspecting the listener shows `TCP *:<port> (LISTEN)`.
The `socat` manual documents `bind=<sockname>` as the option that
restricts the listen address, and it is not passed here.

So on the *pod* side the no-public-ports rule holds exactly as
advertised — but on the **owner's own machine**, a docker-adapter pod's
noVNC endpoint is reachable from the local network, gated only by the
8-character VNC password.

This makes `docs/guides/computer-use-showcase.md:129-141` incomplete
rather than wrong. Its four bullets are all about the pod and the
container, and its LAN-unreachability check is stated for the container.
It does not mention the local socat listener, which is the one socket
in the chain that is not loopback-bound.

The SSH-based adapters do not share this: `ssh -L <local>:localhost:<remote>`
with no bind address binds loopback by default
(`internal/adapter/sshonly/connector.go:128-133`,
`internal/adapter/skypilot/connector.go:88-96`,
`internal/forward/forward.go:63-67`). Daytona delegates the bind to
`daytona workspace forward`
(`internal/adapter/daytona/connector.go:96-113`) — *inference, not
read:* its bind address is not visible in this repo and was not
verified.

**Why this matters for multi-viewer:** a design that reaches for
"the teammate connects to the owner's machine" will find that on the
docker path it *already works*, by accident, with no design at all. It
would be easy to mistake that for a feature. It is an unreviewed
exposure, and the design should either fix it (`bind=127.0.0.1`) or
name it as the mechanism it is choosing deliberately.

### W2 — The password-bearing URL is printed and serialised routinely

Not a defect under solo-first — the owner needs the URL and the fragment
keeps it out of HTTP logs. But it is printed on every `pod start`
(`internal/cli/computeruse.go:455` via `:394-396`) and serialised as
`view_url` in JSON and YAML (`internal/cli/output.go:38`, `:127-128`).
CI logs, shell history, `pod show --format json` piped into a file, or
a terminal recording all capture the credential. The fragment property
(`internal/computeruse/types.go:149-151`) is real and defends a
different threat than the one a shared credential faces.

### W3 — `-AlwaysShared=0` is load-bearing and undocumented

It is the one flag in the Xvnc argv
(`internal/computeruse/backend.go:373`) with no comment explaining what
it does or why it is there, while every neighbouring flag has several
paragraphs. It is also the only flag on that line whose meaning
*changes* under multi-viewer. Its behaviour with two simultaneous
clients has not been tested in this repo — there is no test asserting
anything about it, and the only prose mentioning it
(`docs/guides/computer-use-showcase.md:120`) is a transcription of the
command line. A design that adds viewers without first establishing
what it does today is designing against an assumption.

Related asymmetry worth a look while in there: the x11vnc path passes
`-shared` (`internal/computeruse/backend.go:443`) — the two backends do
not obviously agree on sharing policy, and nothing in the repo
reconciles them. *Inference:* on its face `-shared` and
`-AlwaysShared=0` point in opposite directions, which would mean the
two backends already behave differently when a second client connects.
Not verified; worth verifying before either is relied on.

---

## 10. Open questions this analysis could not answer from the code

1. **What does a second simultaneous client actually do today?** The
   flags are readable; the behaviour is not, because nothing in the
   repo tests two clients against one stack. Requires a live experiment.
2. **Does noVNC request a shared connection?** noVNC's default RFB
   shared-flag behaviour is not pinned anywhere in this repo and
   determines the answer to (1).
3. **What is Daytona's forward bind address?** It shells out to
   `daytona workspace forward`
   (`internal/adapter/daytona/connector.go:96-113`); whether that binds
   loopback or wildcard is not determinable from this codebase. Matters
   for whether W1 is docker-only.
4. **Is there an intended identity source for a teammate?** ADR-012
   states no auth and no RBAC
   (`docs/adr/adr-012-solo-first-team-later.md:24`), and no user model
   exists in the code. Whether the design may introduce one, or must
   borrow from wsm/aps, is a product decision this analysis cannot make.
5. **Does the multi-viewer feature intend to supersede ADR-014's
   no-public-ports rule?** If yes, the risks in R3 are being accepted
   rather than avoided, and the whole analysis reads differently.
   Only the design can answer.
