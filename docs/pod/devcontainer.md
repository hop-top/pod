# devcontainer runtime

`pod launch --runtime devcontainer` runs the harness in a long-lived
container on the pod host (any Docker host), inside a tmux session.
Claude Code, Codex, opencode and Pi come from one image.

## When it is chosen

Auto-selection order: `devvm`, `devcontainer`, `host` (ADR-007).
devcontainer wins when devvm is unavailable (no virtualization on the
host) or does not support the harness (Pi), and Docker is usable with
the harness image present or buildable. `host` stays the last resort.
`--runtime devcontainer` forces it; an unavailable runtime errors
with the reason and never falls back.

## Image

Definition: `internal/runtime/harnessimage/Dockerfile`, embedded in
the pod binary and piped to `docker build -` on the pod host. It has
no build context of its own; the supervisor (hsd) source comes in as
the named build context `hsd` (see [Build](#build)).

| Part | Pin | Released |
|------|-----|----------|
| base `node:24.22.2-bookworm-slim` (digest-pinned) | 24.22.2 | 2026-10-27 |
| `@anthropic-ai/claude-code` | 2.1.318 | 2026-11-03 |
| `@openai/codex` | 0.166.0 | 2026-10-29 |
| `opencode-ai` | 1.19.5 | 2026-10-28 |
| `@earendil-works/pi-coding-agent` | 1.5.0 | 2026-11-02 |
| build stage `golang:1.27.2-bookworm` (digest-pinned) | 1.27.2 | 2026-10-08 |
| Go toolchain for hsd (`GOTOOLCHAIN`) | 1.27.4 | 2026-11-02 |

Also installed from Debian bookworm: curl, git, openssh-client,
ripgrep, tmux, ca-certificates. (No socat: `hsd bridge` pipes stdio
to the supervisor socket. curl stays for the harnesses; pod itself no
longer uses it, readiness is `hsd ready`.) Harness account `pod`, uid
1001; `/var/lib/hsd` (supervisor state) is root-only, 0700. The
supervisor binary is `/usr/local/bin/hsd`, its entrypoint
`/usr/local/bin/hsd-entrypoint`. No credentials baked in.

Pin rule: exact versions, each at least 14 days old when pinned
unless a security fix. Bump all together and update the dates.

The default tag is `pod-harness:<12 hex of the Dockerfile sha256>`:
changing a pin changes the tag.

## Build

Pod never builds implicitly. Missing image and no opt-in: `Available`
reports false (auto-selection skips it); a forced launch exits 3 with
the fix.

- Supervisor source: hsd has no published release, so the image
  compiles it from a checkout on the pod host. Set
  `POD_HSD_SRC=/abs/path/to/hsd` (path on the pod host). Without it a
  build is refused (`Available` reports false, Prepare exits 2). When
  hsd publishes a release, the two hsd stages in the Dockerfile switch
  to a pinned, checksummed download and this variable goes away.
- Opt in: `POD_DEVCONTAINER_BUILD=1`. Prepare pipes the embedded
  Dockerfile to `docker build --build-context hsd=$POD_HSD_SRC -t
  <tag> -` on the pod host.
- By hand on the pod host: `docker build --build-context
  hsd=/path/to/hsd -t <tag> - < internal/runtime/harnessimage/Dockerfile`.
- `POD_DEVCONTAINER_IMAGE=<ref>` uses another image (it needs tmux
  and the harness binaries).

Both variables are read from the pod process environment.

## Container and volumes

- One container per session name (`pod-<pod>-<tool>`), named the same.
  Created with `sleep infinity`, `--init`, `no-new-privileges`.
  Running: reused. Stopped: started. Absent: created.
- `Spec.Workdir`, when set (absolute, no `:` or spaces), is
  bind-mounted at the same path and is the start directory.
  Unset: no bind mount; start directory `/home/pod/work`.
- Login state: one named volume per harness, filled by the
  harness's own login flow. Pod never moves tokens.

| Harness | Volume | Mount |
|---------|--------|-------|
| claude | `pod-harness-claude` | `/home/pod/.claude` (`CLAUDE_CONFIG_DIR`) |
| codex | `pod-harness-codex` | `/home/pod/.codex` |
| opencode | `pod-harness-opencode` | `/home/pod/.local/share/opencode` |
| pi | `pod-harness-pi` | `/home/pod/.pi` |

First login: attach, run the harness's login. Other harnesses
(aider, ...) are not supported here; use `--runtime host`.

Bind-mounted files keep the host owner. The container user is uid
1001; on a Linux host with a different uid, files in the workdir may
not be writable. Supervisor start prepares the volume roots (see
[supervisor](supervisor.md#harness-homes)): owned by 1001, mode 0700,
before `hsd serve` binds them.

The session supervisor in this image: [supervisor](supervisor.md).
Rolling an existing pod onto a new image:
[upgrading](supervisor.md#upgrading-to-a-new-harness-image).

## Attach, view, stop

Both run on the pod host over SSH with a tty:

- attach: `docker exec -it <ctr> tmux attach-session -t <session>`
- view (read-only, ADR-014): `docker exec -it <ctr> tmux attach-session -r -t <session>`

Prepare reuses a live tmux session (`reused: true`). Stop ends the
tmux session and leaves the container; a stopped container keeps
its volumes. Removing the container is a separate, future verb. After
rebuilding the image, an existing container still runs the old one
until it is removed on the host (`docker rm <ctr>`).

Prepare checks the harness binary inside the container and exits 3
with the fix when absent; it never installs.
