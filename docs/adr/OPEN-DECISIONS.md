# Open Decisions

Decisions that need to be made before or during implementation.

---

## Language / Build

- [ ] **Language choice.** Go is implied (hop.top family is Go),
  but not formally decided. ADR needed if any consideration of
  alternatives.
- [ ] **Build system.** justfile? Makefile? goreleaser config?
- [ ] **Module path.** `hop.top/pod`? `github.com/ideacrafterslabs/pod`?
- [ ] **Minimum Go version.** 1.22+? 1.23+?

## SkyPilot Integration

- [ ] **SkyPilot invocation method.** Shell out to `sky` CLI?
  Import SkyPilot as Python lib via subprocess? Go bindings?
- [ ] **SkyPilot version pinning.** Which version(s) supported?
- [ ] **Provider abstraction.** Does pod expose provider-specific
  flags, or does SkyPilot handle all provider differences?
- [ ] **SkyPilot state sharing.** Does pod maintain its own state
  DB, or read SkyPilot's `~/.sky/` state?

## vLLM Integration

- [ ] **vLLM invocation.** SSH + remote `vllm serve` command?
  systemd unit? Docker on the pod?
- [ ] **Model template format.** YAML? TOML? Embedded Go structs?
  Where do templates live (bundled vs fetchable)?
- [ ] **Model template update mechanism.** How are templates
  updated without releasing a new pod binary?
- [ ] **Health check mechanism.** Poll `/health` endpoint?
  Check PID? Both?

## SSH & Sessions

- [ ] **Dotfile sync mechanism.** rsync? scp? Embedded in pod
  binary on remote? Which dotfiles by default?
- [ ] **tmux vs screen.** tmux assumed; should screen be
  supported as fallback?
- [ ] **SSH config management scope.** Only add entries? Also
  clean up stale entries on destroy? Namespace prefix?
- [ ] **Port forwarding persistence.** SSH tunnel (`-L`)? autossh?
  Pod daemon on remote?

## Naming

- [ ] **Docker dict implementation.** Adjective + noun from two
  word lists (like Docker), or single combined list?
- [ ] **Name uniqueness enforcement.** Per-user unique? Global
  unique? Collision handling?
- [ ] **Format token escaping.** How to use literal `%` in format?

## Config

- [ ] **Config file location.** `~/.config/pod/config.yaml`?
  XDG compliance? kit/config determines this?
- [ ] **Config file format.** YAML? TOML? JSON? (kit/config
  may dictate.)
- [ ] **Env var sync security.** How are secrets stored on the
  remote pod? Ephemeral env only? Encrypted at rest?

## Launch

- [ ] **Tool registry format.** How does pod know which tools
  are `remote-ide` vs `local-agent`? Hardcoded? Config?
  Plugin system?
- [x] **Tool detection.** Agent harnesses run on the pod, and
  pod checks the binary exists inside the selected runtime before
  starting a session; a missing one is NOT_FOUND (exit 3) with the
  fix, never a silent install. See
  [ADR-007](adr-007-launch-unified-command.md).
- [ ] **Env var convention.** `OPENAI_BASE_URL` for all tools?
  Per-tool env var overrides?

## Agent

- [ ] **Agent implementation.** Built-in REPL? Delegate to
  existing tool? How deep is the agent feature?
- [ ] **Codebase indexing.** What indexes `--context <path>`?
  Embedded or external?
- [ ] **Agent vs `pod launch claude`.** Is `pod agent` distinct
  enough from `pod launch claude`? Could be aliased?

## Computer-use

- [x] **GUI stack choice.** CLOSED — the RFB server is pluggable,
  not pinned. Two backends: TigerVNC `Xvnc` (framebuffer + RFB in
  one process) and Xvfb + x11vnc (two processes, x11vnc attaches
  to the Xvfb display). `computer-use.backend` defaults to `auto`,
  which probes the pod with `command -v` and picks what it has,
  preferring TigerVNC — one process is one thing to supervise and
  one PID to reap, with no wait loop before the server can attach.
  Which RFB server an image carries is a property of the image,
  not of pod, so neither is hardcoded; a pod carrying neither
  fails preflight with a `NOT_FOUND` envelope naming the packages
  to install.

  noVNC is **not** part of this choice: it is the websocket bridge
  that lets a browser speak RFB, so it fronts both backends.

  Corrects an earlier claim in this file that x11vnc was stalled
  at 0.9.13 — 0.9.17 shipped 2025-05-01 and is what Debian trixie
  (`0.9.17-1`) and Fedora EPEL 8/9 carry.

  View-only is server-enforced in both, via each one's own knob:
  `-AcceptKeyEvents=0 -AcceptPointerEvents=0` for Xvnc (which has
  no `-ViewOnly` parameter), `-viewonly` for x11vnc. Neither
  password file is a view-only mechanism — a lone entry is
  full-access in both formats.

  KasmVNC still recorded as a single-binary alternative (built-in
  web server and client, no noVNC or websockify), caveat: its
  `-hw3d` GPU path needs DRI3, which proprietary NVIDIA drivers do
  not provide. TigerVNC, KasmVNC, and x11vnc are GPL-2.0; Xvfb is
  MIT/X11 — shell out to all, never vendor into the Go binary.
  See [ADR-014](adr-014-screenshare-view-only.md).
- [x] **Pod-side agent launcher.** CLOSED — the missing shape is
  `computeruse.DisplayRunner.Start`: it runs a command on the pod
  with the live stack's `DISPLAY` exported, which is the only way
  to draw on the framebuffer a viewer watches.

  Transport is `domain.Connector.Exec`, **not** `ssh.SSHClient`.
  SSH-ness was the wrong question here for the same reason it was
  wrong for the tunnelling gate: docker reaches a shell through
  `docker exec` with a nil `SSHConfig`, and a docker-based showcase
  depends on that path. The stack probe takes the `Connector` too,
  so the whole path has one transport.

  `DISPLAY` is read off the live stack via `Stack.DisplayEnv()` and
  never re-derived; a caller that supplies its own is rejected.
  Refusals are structured and keep the two causes apart, as
  `pod launch viewer` does: `USAGE`/2 naming
  `pod create --computer-use` for a pod without the capability,
  `NOT_FOUND`/3 naming `pod start` for a capable pod whose stack is
  down. Nothing runs on either path.

  The process outlives the `Exec` call by being detached —
  `setsid nohup <cmd> </dev/null >log 2>&1 &` — with its PID
  recorded under the stack's state dir, where teardown already
  reaps. Deliberately **not** built: no restart, no health check,
  no log streaming, no readiness signal; a crash goes unnoticed, a
  repeated name overwrites the earlier pid file, and pod stop takes
  the process with the stack.

  It is an internal API, not a launch tool: the showcase runner
  calls it, no top-level verb is added (budget is full at 11/11),
  and `pod launch <agent>` still spawns locally and still says so.

  Still open, and split out below: getting the agent binary onto
  the pod, and whose credentials it runs under.
  See [ADR-014](adr-014-screenshare-view-only.md).
- [~] **Agent provisioning on the pod.** PARTIALLY CLOSED — the
  image-shipped half is decided, the operator-supplied half is not.
  Pod-side exec runs a
  command; it does not install one. How does an agent binary get
  onto the pod — baked into the image, pushed at start, fetched by
  the pod — and whose credentials does it run under once there?
  The exec path is indifferent to the answer, which is why it
  shipped without one.
  **Answered for a process that ships with the image:** baked in at
  build time, running as the image's own unprivileged user, started
  through `Connector.Exec`. The showcase's `news-assistant` is the
  worked example — `COPY` in `examples/showcase/Dockerfile`, run by
  `cli.App.StartOnDisplay`, with none of the operator's credentials
  reaching the pod. Uploading at start was rejected: it makes the
  agent a runtime dependency of the operator's filesystem, so a pod
  nobody uploaded to has a display and nothing to draw on it, and the
  version on the pod depends on who ran the command last. Writing it
  through `Exec` was rejected as quoting-fragile and invisible to the
  image's version pinning.
  **Still open for an operator-supplied agent binary** — one not
  shippable in the image, plausibly needing the operator's own
  credentials. Nothing has been decided about uploading that, pinning
  it, or whose identity it assumes once running. Closing this entry
  needs that half.
- [ ] **Idle reaping without a verb.** The idle timeout is swept
  on `pod start`, because pod runs no daemon. An idle viewer
  therefore survives until something walks past. If that latency
  ever matters, the options are a sweep on more verbs, an
  explicit opt-in verb, or a daemon — each a bigger commitment
  than the current opportunistic sweep.
- [ ] **Long-term transport.** VNC/noVNC picked for v1
  simplicity. Is WebRTC (lower latency, better path to
  interactive control) worth the complexity later? Target if so:
  m1k1o/neko (Apache-2.0, ICE-lite single-port mode,
  server-enforced view-only roles), with Selkies as the
  bare-metal fallback.
- [ ] **Browser-based terminal view.** Not being built now. If
  the terminal view ever needs a browser surface, candidates are
  `asciinema stream --local` (3.x, loopback HTTP server,
  uni-directional protocol so read-only is structural; GPL-3.0,
  shell-out only) and ttyd or sorenisanerd-gotty wrapping
  `tmux attach -r` (MIT, read-only by default). Ruled out: sshx
  (self-hosting explicitly unsupported), upterm (its
  `--read-only` governs SFTP, not terminal input, and it needs a
  relay), wetty (no read-only mode).
- [ ] **Recording / replay.** Record viewer sessions for later
  review (agent audit trail)? Storage, retention, format?
- [ ] **Control handoff.** View-only locked for v1. If control
  ships later: how does ownership pass (agent pauses, user
  drives, hands back)? Session model must not preclude it.
- [ ] **Multi-viewer.** Solo-first (ADR-012): viewer = pod owner.
  If pairing/demo viewing ships later, per-viewer auth/tokens or
  "SSH access = view access"? Note that tmux `server-access`
  ACLs stay off for the single-user case — the owner and root
  are always permitted, so an ACL buys nothing today.
- [ ] **Concurrent terminal attaches.** tmux natively allows
  multiple read-only attaches — fine as-is, or needs
  session-level coordination?
- [ ] **Idle-timeout default.** Is 1800s right? Balance stray
  `Xvnc` overhead vs surprise teardown mid-watch.
- [ ] **Ephemeral adapter behavior.** Hard-block
  `--computer-use` on e2b-style sandboxes at create time, or
  attempt best-effort and fail at runtime?
- [ ] **Scrollback for the terminal view.** Read-only tmux
  clients cannot enter copy-mode (tmux issue #3488), so the
  viewer sees the live tail only. Accept, or pipe a separate
  scrollback feed?

## Distribution

- [ ] **Release mechanism.** goreleaser? GitHub releases?
  Homebrew tap? `go install`?
- [ ] **Self-update.** kit/upgrade handles this, but what
  update channel? Stable/nightly?
- [ ] **Plugin/extension system.** Should pod support plugins
  for new providers, tools, or dict sources?

## Interop

- [ ] **wsm event schema.** What events does pod emit? Pod
  created, destroyed, model started, model stopped?
- [ ] **tlc integration depth.** Auto-create tasks on pod
  create? Link to tracks?
- [ ] **uhp hook points.** Which lifecycle events expose hooks?
  Pre/post create, destroy, model serve, SSH connect?
- [ ] **usp daemon packaging.** How is usp installed on the pod?
  Part of pod setup? Separate install step?
- [ ] **eva contract definitions.** What contracts validate?
  Pod spec? Model deploy args? Config values?
- [ ] **asm session registration.** What session metadata does
  pod register? Tool, pod, model, timestamp, duration?
