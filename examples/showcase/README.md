# Showcase pod image

The container image behind the computer-use showcase: an assistant
browses news sites on a pod's virtual display while the owner watches
view-only through a forwarded noVNC viewer.

This is the *pod* image — what `pod create --provider docker
--computer-use` runs. It carries the display stack; it does not start
it. `pod start` brings the stack up itself over `docker exec`, so
baking in a running Xvnc would hand the provisioner a stack it did not
create and cannot reap.

## What it carries

`pod start` preflights the pod with `command -v` for every binary the
chosen backend needs (`internal/computeruse/backend.go`). A pod that
misses one is refused with a NOT_FOUND envelope naming the missing
packages, so this list is the contract:

| Backend | Binaries | Status |
|---|---|---|
| `tigervnc` | `Xvnc`, `vncpasswd`, `novnc_proxy` | all present |
| `x11vnc` | `Xvfb`, `x11vnc`, `novnc_proxy` | all present |

Both ship, so the image answers `auto`, `tigervnc`, and `x11vnc`.
`auto` picks TigerVNC, first in the registry's preference order.

Also present: `xdpyinfo` (what the health probe asks whether the
display is answering), `socat` (the docker connector's `Forward` runs
one inside the container), and `chromium`.

## Two Debian naming traps

Worth knowing before editing the package list, because both fail as
"binary absent" rather than as a build error:

- **`vncpasswd` is not in `tigervnc-common`**, despite that being the
  package the preflight's suggested fix names. Debian builds TigerVNC
  under `tigervnc*` names and registers the generic ones through
  `update-alternatives`. The binary is `/usr/bin/tigervncpasswd` in
  **`tigervnc-tools`**; installing that package is what creates
  `/usr/bin/vncpasswd`. (`Xvnc` is the same arrangement over
  `Xtigervnc`, but arrives with `tigervnc-standalone-server`.)
- **`novnc_proxy` is not on `PATH`.** The `novnc` package installs it
  to `/usr/share/novnc/utils/novnc_proxy`. The Dockerfile symlinks it
  into `/usr/local/bin`.

## Build

```sh
docker build -t pod-showcase:trixie .
```

## Pinned versions

Every package is pinned, so the build fails loudly if a version goes
away rather than silently installing something else. Base image:
`debian:trixie-slim`.

| Package | Version |
|---|---|
| `tigervnc-standalone-server` | `1.15.0+dfsg-2.1~deb13u1` |
| `tigervnc-common` | `1.15.0+dfsg-2.1~deb13u1` |
| `tigervnc-tools` | `1.15.0+dfsg-2.1~deb13u1` |
| `x11vnc` | `0.9.17-1` |
| `xvfb` | `2:21.1.16-1.3+deb13u3` |
| `novnc` | `1:1.6.0-2` |
| `x11-utils` | `7.7+7` |
| `socat` | `1.8.0.3-1` |
| `chromium` | `151.0.7922.169-1~deb13u1` |
| `chromium-sandbox` | `151.0.7922.169-1~deb13u1` |

## Chromium runs with `--no-sandbox`

`run-chromium` passes `--no-sandbox`, and that is a real security
cost rather than a stylistic choice. Measured behaviour:

| Configuration | Result |
|---|---|
| sandbox on, no `chromium-sandbox` | `No usable sandbox!`, exit 1 |
| sandbox on, package installed, default seccomp | `Failed to move to new namespace ... Operation not permitted`, FATAL, exit 133 |
| sandbox on, package installed, `--security-opt seccomp=unconfined` | runs |
| `--no-sandbox`, default seccomp | runs |

The sandbox needs both the setuid helper (installed here) *and*
permission to create namespaces, which Docker's default seccomp
profile denies. Passing `--security-opt seccomp=unconfined` restores
it — but the docker adapter builds its own `docker run` argv and
`ValidateOverrides` rejects unknown `docker.*` keys, and there is no
`docker.security-opt`. Under `pod create` today the flag cannot be
passed, so `--no-sandbox` is forced.

What it costs: Chromium's renderers lose their privilege separation,
so a compromise from a hostile page gets the browser process's access
to the container rather than being confined to a locked-down renderer.
The container boundary and the unprivileged `pod` user are then the
only things between a bad page and the pod. Fine for a demo browsing
known news sites; **not** fine for arbitrary or untrusted URLs.

To get the sandbox back outside `pod`:

```sh
docker run -d --security-opt seccomp=unconfined pod-showcase:trixie
# then drop --no-sandbox from run-chromium
```

## Architecture support

**Verified on `linux/arm64` only.** Built and exercised on Docker
29.4.0. `linux/amd64` is **untested** — every pinned version exists
for amd64 in Debian trixie, but nothing here has been run there, so
treat amd64 as unverified rather than supported.

## What was verified

On a clean `--no-cache` build:

- image builds with every pin honoured
- container stays up under a bare `docker run -d` (no command), which
  is how the adapter starts it
- preflight probe returns all three binaries for *both* backends
- `Xvnc` comes up at 1280x800 depth 24; `xdpyinfo` sees `:1`
- the health probe script returns its marker, `1 5901 6080`
- RFB answers `RFB 003.008` on 5901; noVNC returns `HTTP/1.1 200 OK`
  for `/vnc.html` on 6080
- both ports bind `127.0.0.1` only — nothing is reachable off the pod
  without a forward
- Chromium loads a live news page on `:1`, window titled
  `NPR : National Public Radio - Chromium`
