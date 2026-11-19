# ADR-014: Computer-Use as a Pod Capability

**Status**: Accepted
**Date**: 2026-08-20
**Author**: jadb

---

## Decision

Computer-use is a capability carried in `PodSpec`, not a
command group. A pod either has a display its agent can drive,
or it does not. The existing verbs act on that capability:

```bash
pod create rig --gpu H100 --computer-use  # declare capability
pod start rig      # pod + display stack up (idempotent)
pod show rig       # reports "computer-use: on" + local view URL
pod launch viewer  # opens the browser onto it
pod launch claude  # agent on the pod; --local runs it here and does NOT drive that display
pod stop rig       # stack down with the pod
pod destroy rig    # torn down with the pod
```

No new top-level verb. `show` stays read-only: it reports the
local view URL, it never opens it. Opening lives under `launch`,
which is already write-tier and whose tool-first signature
(ADR-007) makes `viewer` just another launchable tool.

Hard constraints:

- **View-only.** Enforced by the server, not by client UI and not
  by the password file — see [GUI stack](#gui-stack) for the
  per-backend flags, and `tmux -r` for the terminal view.
  Interactive control by a second human is a future
  decision, not a mode of this one. The agent drives the display
  through the pod, never through the viewer.
- **Only pod-side processes drive the display.** `DISPLAY` names
  an X server on the pod, so a process has to be executing on the
  pod to draw on it. `pod launch <agent> --local` is a *local*
  agent launcher — it forwards the model port and spawns the binary
  on the user's own machine — so it cannot, and must not pretend
  to. (Without `--local`, ADR-007's 2026-11-19 amendment runs the
  agent on the pod, where `DISPLAY` is its own.)
  Exporting the pod's `DISPLAY` into a locally spawned process
  would name the *user's* X server: the agent would draw on the
  wrong screen or fail with an error naming neither machine. The
  launcher therefore withholds it and says so on stderr. The shape
  that *can* drive the display is
  [pod-side exec](#pod-side-exec), which runs the process on the
  pod instead — it is an internal API, so `pod launch <agent>`
  keeps its limitation and its note.
- **No public ports, ever.** The web endpoint binds to localhost
  on the pod and reaches the user exclusively through the managed
  SSH local forward (reaffirms ADR-005).
- **Solo-first.** The viewer is the pod owner watching their own
  agent. Third-party viewers, tokens, and multi-viewer auth are
  post-1.0 (reaffirms ADR-012).

Two views onto the same pod:

| View | Opened by | Transport |
|------|-----------|-----------|
| gui (default) | `pod launch viewer` | an RFB server → noVNC over SSH forward |
| terminal | `pod launch viewer --terminal` | read-only tmux attach (`tmux attach-session -r`) |

Sessions register as a `share` type (see
[sessions](../api/sessions.md)); a viewer session observes a
target session, it never drives one — `session.resume` does not
apply to it.

## Context

Agents increasingly do visible work: driving a browser, running
GUI tools, iterating in a terminal. Pod could deploy the model
and attach the tool, but there was no display on the pod to act
on and no way to watch it being acted on. Computer-use closes
both halves at once, and they are the same half: the display
exists so pod-side processes can use it, and a viewer is what
makes that use observable.

What computer-use does *not* do is make `pod launch <agent>` such
a process. That verb spawns the agent locally, which is the right
shape for a tool the user drives interactively at their own
terminal, and the wrong shape for one that has to draw on a
framebuffer 100ms away. Keeping the two apart is why the display
promise is scoped to pod-side execution rather than to "the
agent" generically.

Framing this as a capability rather than a feature keeps the
lifecycle in one place. The display stack has exactly the
lifetime of the pod, so it belongs to the pod's verbs. A
parallel command group would have to re-answer start, stop,
status, and teardown for a resource it does not own.

`show` versus `launch` follows ADR-008's static-versus-side-
effecting split: reporting the URL is inspection, opening it is
an action. ADR-011 governs resolution — the verbs take a pod
name or resolve the active pod, with ambiguity erroring with
guidance.

### GUI stack

The RFB server is pluggable; noVNC is not part of that choice.
noVNC is the websocket bridge that lets a browser speak RFB at
all, so it fronts every backend. Removing it would mean no
browser view, not a different one.

Two backends are supported:

| Backend | Processes | Debian packages |
|---------|-----------|-----------------|
| `tigervnc` (default preference) | `Xvnc` — framebuffer + RFB in one | `tigervnc-standalone-server`, `tigervnc-tools` |
| `x11vnc` | `Xvfb` for the framebuffer, `x11vnc` attaching to it | `xvfb`, `x11vnc` |

Every backend also needs `novnc` for the bridge.

The package names are the ones verified against Debian trixie
(tigervnc 1.15.0), not the ones the executable names suggest.
Debian builds TigerVNC under `tigervnc*` names and registers the
generic ones through `update-alternatives`, which splits them
across two packages: `Xvnc` is `/usr/bin/Xtigervnc` from
`tigervnc-standalone-server`, while `vncpasswd` is
`/usr/bin/tigervncpasswd` from `tigervnc-tools`.
`tigervnc-common` provides neither and is not worth naming.

`novnc` is the other name that cannot be guessed: it installs
nothing on `PATH`, its only executable being
`/usr/share/novnc/utils/novnc_proxy`. The preflight therefore
accepts that path as well as `PATH`, because a `PATH`-only probe
would reject a pod on which `novnc` is correctly installed. The
script resolves its own location before deriving its web root, so
running it by absolute path behaves the same as running it from
`PATH`.

`computer-use.backend` defaults to `auto`, which probes the pod
for those executables and picks what it has, preferring TigerVNC —
one process is one thing to supervise and one PID to reap. Which
RFB server an image carries is a property of the image, not of
pod, so hardcoding either one is wrong. A pod carrying neither
fails preflight with a `NOT_FOUND` envelope naming the missing
executables and the packages that provide them, rather than
dying on a raw `command not found` from the remote shell.

View-only is enforced by the server in both, through each one's
native knob:

| Backend | Input block | Loopback |
|---------|-------------|----------|
| `tigervnc` | `-AcceptKeyEvents=0 -AcceptPointerEvents=0` (there is no `-ViewOnly` parameter) | `-localhost yes` |
| `x11vnc` | `-viewonly` — "All VNC clients can only watch" | `-localhost`, which implies `-listen localhost` |

Neither password file is a view-only mechanism. In TigerVNC's
`rfbauth` format the first entry is the full-control password;
under x11vnc's `-passwdfile` a lone password line is likewise
full-access, and a view-only password is only ever a later line
(after `__BEGIN_VIEWONLY__`). In both cases the password is a
connection gate and the flags above do the blocking. x11vnc gets
its password through `-passwdfile` rather than `-storepasswd`,
because `-storepasswd pass file` takes the credential as an argv
word and would expose it in `ps` on the pod.

Health-checking and teardown stay shared: `xdpyinfo` asks the
display whether it answers, which holds whichever server created
it, and teardown reaps PIDs recorded in the state dir. Only the
start script is backend-specific.

KasmVNC is recorded as a single-binary alternative — built-in
web server and client, so no noVNC or websockify — with one
caveat: its `-hw3d` GPU path needs DRI3, which proprietary
NVIDIA drivers do not provide.

TigerVNC and KasmVNC are both GPL-2.0, x11vnc and Xvfb are
GPL-2.0 and MIT respectively. Pod shells out to all of them;
none is ever vendored into the Go binary.

### Terminal view

`tmux -r` is an alias for `-f read-only,ignore-size`. For that
client, only keys bound to `detach-client` or `switch-client`
have any effect, and `ignore-size` means the viewer cannot
resize the driver's session.

It is not a boundary against the socket owner: `server-access`
states that the server owner and root "cannot be changed and are
always permitted access". Under solo-first the viewer *is* the
owner, so this is a stated trust assumption, not a defect.
`server-access` ACLs should **not** be added for the
single-user case — they defend against a threat model pod does
not have.

One genuine limitation to carry: read-only clients cannot enter
copy-mode, so the viewer has no scrollback (tmux issue #3488)
and sees the live tail only.

### Pod-side exec

The display exists so pod-side processes can use it, and until now
nothing started one. `computeruse.DisplayRunner.Start` is that shape:
it runs a command on the pod with the live stack's `DISPLAY` exported.

**Transport is `domain.Connector.Exec`, not `ssh.SSHClient`.** This is
the same correction the tunnelling gate already carries: SSH-ness is
the wrong question. The docker adapter reaches a shell through
`docker exec` with a nil `SSHConfig`, and a showcase built on a docker
image depends on that path working. Gating on SSH would have denied
docker a display it is running. The stack probe takes the `Connector`
for the same reason, so the whole path has one transport.

**`DISPLAY` comes from `Stack.DisplayEnv()`, never re-derived.** The
value is read off the live stack's marker, which is what the start
script wrote; `TestStartScriptExportsTheStackDisplay` pins the two
together so a change to one cannot silently diverge from the other.
A caller that supplies its own `DISPLAY` is rejected rather than
merged: the running stack is the only authority on which framebuffer
exists.

**Refusal is structured and two-valued**, matching
`pod launch viewer`, because the two causes need different fixes:

| Condition | Envelope | Fix named |
|-----------|----------|-----------|
| pod never declared computer-use | `USAGE`, exit 2 | `pod create <name> --computer-use` |
| capable, no live stack | `NOT_FOUND`, exit 3 | `pod start <name>` |
| no transport at all | `GENERIC`, exit 1 | `pod ps` |

Nothing runs on any of those paths. A process is never started
without a display in the hope that it copes.

**The process outlives the call.** `Exec` returns when the shell it
spawned exits, so a command started plainly would die with it. The
process is detached instead — `setsid nohup <cmd> </dev/null >log
2>&1 &` — putting it in a new session with no controlling terminal
(`setsid`), immune to `SIGHUP` on images without `setsid` (`nohup`),
unable to block on a terminal that is not attached (`</dev/null`), and
backgrounded so the shell can exit. Its PID is recorded under
`StateDir`, next to the stack's own pid files, which is what the
existing teardown already reaps.

**Limits, stated rather than implied.** This is a minimal exec path,
not a remote-process supervisor:

- A process that crashes stays crashed. Nothing notices, nothing
  restarts it, and the next caller learns only by looking at the pod.
- Stopping the pod takes the process with it, as it takes the stack.
  There is no drain and no notification.
- Starting the same name twice overwrites the first pid file and
  leaves the first process running with no recorded handle. Callers
  that care must pick distinct names.
- No log streaming, no health check, no readiness signal. The log is
  a file on the pod.

**It is an internal API, not a `pod launch` tool.** The showcase
runner has to start a browser and, later, an assistant, and both are
the same three steps. A user-facing tool would route each through argv
parsing and a registry entry to reach them. It adds no top-level verb —
the budget is full at 11/11 — and no new tool kind. `pod launch
<agent>` is unchanged and still spawns locally.

## Rejected

- **A `pod share` command group.** The original design put start,
  stop, status, and teardown behind a new top-level `share` verb.
  Rejected: this is computer-use, not a bolted-on sharing
  feature, and a parallel verb duplicates lifecycle the pod verbs
  already own. Pod's top-level verb budget (kit
  `MaxTopLevelVerbs: 11`) is also already full at 11/11, so a
  twelfth verb would have failed kit validation outright.
- **Opening the viewer from `show`.** Would make an inspection
  verb side-effecting, breaking ADR-008.
- **Folding the viewer into a pod-first signature.** `launch` is
  tool-first (ADR-007); `viewer` is a tool like any other.
- **Public view URLs** — violates ADR-005; the display must never
  be reachable without the pod's SSH credentials.
- **Pinning one RFB server.** An earlier draft rejected Xvfb +
  x11vnc outright on the grounds that x11vnc was
  maintenance-stalled at 0.9.13. That was wrong: x11vnc 0.9.17
  shipped 2025-05-01 and is the version in Debian trixie
  (`0.9.17-1`) and Fedora EPEL 8/9. Both pairings are now
  supported, and the real trade-off is the one recorded above —
  one process versus two, against whichever the pod image
  actually carries. TigerVNC is only the *preference*: one
  process is one thing to supervise and one PID to reap, and it
  needs no wait loop for the framebuffer to come up before the
  server can attach. Neither is hardcoded, because the packages
  an image ships are not pod's to assume.
- **E2B GUI support** — its Desktop SDK live view is E2B-hosted
  and internet-reachable, which violates no-public-ports; e2b's
  `Forward` is also unimplemented. E2B stays terminal-only.

## Consequences

- `PodSpec` grows a computer-use flag; `pod create --computer-use`
  sets it and `pod show` reports it.
- Display stack starts with `pod start` and stops with
  `pod stop`; `pod destroy` removes it with the pod. No separate
  teardown path exists.
- `viewer` joins the `pod launch` tool registry, with a
  `--terminal` variant for pods with no GUI stack. It carries no
  `--port`: it opens a forward `pod start` created, so a
  viewer-time port could not bind anything. `computer-use.port`
  pins the local port where the forward is actually opened.
- `pod launch <local agent>` on a computer-use pod prints the
  display-scope limitation on stderr and withholds `DISPLAY`.
- The idle timeout is enforced by a sweep on `pod start`, not by a
  daemon pod does not have. An idle viewer survives until a verb
  walks past; `computer-use.idle-timeout: 0` disables the sweep.
- `share` session type with `mode` and `target_session` metadata;
  usp tracks the display stack in `display.json`.
- New `pod.computer-use.started` / `pod.computer-use.stopped`
  events.
- Adapters degrade unevenly: VMs support GUI fully, docker
  depends on the image, ephemeral sandboxes (e2b) are
  terminal-only — `pod create --computer-use` fails loudly on
  those, never silently.
- The GUI gate is the transport's forwarding capability, not its
  SSH-ness. A connector declares it by implementing
  `domain.PortForwarder`; not implementing it means incapable, so
  an adapter that forgets to opt in refuses the view rather than
  promising one. Asking about SSH instead was wrong in both
  directions: it denied docker, which forwards through socat with
  no SSH, and it would have admitted any SSH transport whose
  `Forward` does nothing.
- The terminal view keeps its own, narrower gate: a non-nil
  `SSHConfig`, because a read-only tmux attach is an SSH
  connection and nothing else. Docker satisfies the GUI gate and
  not this one.
- Config keys `computer-use.enabled`, `computer-use.idle-timeout`,
  `computer-use.port`, `computer-use.backend`
  (`auto` | `tigervnc` | `x11vnc`, default `auto`).
- A pod image lacking every RFB server fails at `pod start` with a
  `NOT_FOUND` envelope listing the packages to install, rather
  than with a raw remote shell error.
- A process can now be started on the pod under the stack's
  `DISPLAY` — see [pod-side exec](#pod-side-exec). It is an
  internal API over `domain.Connector.Exec`, detached so it
  outlives the call, with no supervision beyond that.
- Transport (VNC vs WebRTC), recording, control handoff, and
  multi-viewer remain open. So does getting an agent *binary* onto
  the pod in the first place, and whose credentials it runs under:
  pod-side exec runs a command, it does not install one. See
  [OPEN-DECISIONS](OPEN-DECISIONS.md).
