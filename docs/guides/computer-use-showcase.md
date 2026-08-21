# Computer-Use Showcase

This guide walks the full computer-use path end to end: build the showcase
image, create a pod that carries a virtual display, start it, and watch what
runs on it from your browser, view-only. It needs Docker and nothing else.

Everything below was run on Docker 29.4.0, `linux/arm64`, before it was
written down. Where something was not run, it says so.

## 1. What the showcase is

A pod created with `--computer-use` carries a virtual display. Processes
running *on the pod* draw on it; you watch from your browser through a
noVNC viewer forwarded to `localhost`. The display stack follows the pod's
own lifecycle — `pod start` brings it up, `pod stop` takes it down.

The showcase image adds an assistant that browses news sites on that
display. It is a **scripted browse-and-record loop with no model in it**:
it walks a fixed list of URLs, waits a fixed dwell on each, and appends the
page title to a notes file. It does not read, rank, or summarise anything.
See [examples/showcase/README.md](../../examples/showcase/README.md) for
what it does and does not do.

The point of the demo is the *mechanism* — a process drawing on a pod's
display, watched live and view-only — not the assistant's intelligence.

## 2. Building the image

```bash
# From the repository root
cd examples/showcase
docker build -t pod-showcase:trixie .
```

Every package is pinned, so a build fails loudly if a version goes away
rather than quietly installing something else. The image carries both
display backends (`tigervnc` and `x11vnc`), Chromium, and the assistant.

`linux/arm64` is verified on native hardware. `linux/amd64` is verified
**under emulation only** — built and exercised with `--platform
linux/amd64` on an arm64 host. Nothing has been run on native x86-64
hardware.

## 3. Pod lifecycle

```bash
# Create a pod that carries a display
pod create showcase --provider docker --computer-use \
  --image pod-showcase:trixie

# Start it; the display stack comes up with the pod
pod start showcase
```

`pod start` prints the local view URL as it brings the stack up:

```text
computer-use: display stack up at
  http://localhost:62929/vnc.html?autoconnect=true#password=cG7r5aPn
Pod "showcase" started
```

`pod show` reports the capability and the same URL, opening nothing:

```bash
pod show showcase
```

```text
Name:          showcase
Provider:      docker
Status:        running
Image:         pod-showcase:trixie
computer-use:  on
View URL:      http://localhost:62929/vnc.html?autoconnect=true#password=cG7r5aPn
```

The port is allocated per start, so expect a different one each time. Pin
it with `computer-use.port`; see [configuration](../configuration.md) for
the other `computer-use.*` keys.

## 4. Watching the view

```bash
# Open the view in your browser
pod launch viewer --pod showcase

# Or print the URL and open it yourself
pod launch viewer --pod showcase --no-open
```

That URL lands **straight on the framebuffer** — no Connect button, no
password prompt. Confirmed in Chrome.

The password rides in the URL *fragment* (after the `#`), which browsers
never send to the server. It reaches the noVNC page as client-side state
only.

Terminal view needs an SSH-capable provider, so on docker it is refused
rather than half-working:

```bash
pod launch viewer --pod showcase --terminal
```

```text
GENERIC: pod "showcase" has no SSH transport; terminal view needs one
Fix: recreate the pod on an SSH-capable provider
     (run `pod adapter list` to see them)
```

## 5. What view-only means

View-only is enforced **by the server**, not by hiding controls in the
page. The pod's Xvnc runs with:

```text
Xvnc :1 -geometry 1280x800 -depth 24 -rfbport 5901 -localhost yes \
  -SecurityTypes VncAuth -rfbauth <passwd> \
  -AcceptKeyEvents=0 -AcceptPointerEvents=0 -AlwaysShared=0
```

A viewer that tries to send input has its input dropped at the VNC server.
Confirmed in Chrome: clicking a link and typing ctrl+L followed by a URL
were both refused, while driving the same pod locally showed the viewer
updating live — so the connection was alive and input specifically
rejected, not simply dead.

## 6. Why no public port is opened

The view is kept off the network at both ends, and both halves
matter.

On the pod:

- `Xvnc` runs with `-localhost yes`, so RFB binds the loopback only.
- noVNC listens on `localhost:6080` (`novnc_proxy --listen localhost:6080`).
- `docker port <pod>` publishes nothing.
- Inside the container both listeners show a local address of
  `0100007F` (127.0.0.1) in `/proc/net/tcp`.

On your own machine:

- The forward `pod start` opens binds `127.0.0.1` only. Connecting to
  the port on the machine's LAN address is refused; connecting on
  loopback works.

That second half is worth stating separately because it is a different
listener from the three above, and it is the one running on *your*
computer rather than on the pod. An earlier version of this guide cited
a `curl` that returned `000` from the LAN address as evidence — that
measurement was a host firewall filtering the request, not the socket
declining it, and the socket did accept LAN connections until the
forward was pinned to loopback.

## 7. Which adapters support it

| Adapter | Computer-use |
|---------|--------------|
| Docker | GUI display, forwarded via `socat` |
| E2B | Rejected at create time |
| Mock | Deliberately incapable; skipped, not failed |

E2B refuses up front rather than creating a pod whose view can never be
reached:

```bash
pod create demo --provider e2b --computer-use
```

```text
USAGE: computer-use is not supported on provider "e2b":
E2B sandboxes expose no port forwarding
```

## 8. Tearing down

```bash
# Stop the pod; the display stack goes down with it
pod stop showcase

# Destroy it
pod destroy showcase --confirm yes
```

`pod stop` prints `computer-use: display stack torn down (pod_stopped)`.
A `pod stop` that runs in a different process than the `pod start` still
reaps the local forward.

Confirm nothing is left behind:

```bash
docker ps -a --format '{{.Names}}' | grep showcase
```

## 9. Honest limits

- **Chromium runs with `--no-sandbox`.** The docker adapter builds its own
  `docker run` argv and has no `docker.security-opt` key, so the
  `--security-opt seccomp=unconfined` that the sandbox needs cannot be
  passed under `pod create`. Renderers lose their privilege separation;
  the container boundary and the unprivileged `pod` user are then the only
  things between a hostile page and the pod. Fine for known news sites,
  not fine for arbitrary or untrusted URLs. The full measurement table is
  in [examples/showcase/README.md](../../examples/showcase/README.md).
- **The assistant is not an agent.** No model, no reading, no decisions.
  The `match` keywords in `topics.yaml` are documentation only and filter
  nothing.
- **Nothing supervises the assistant.** It is started detached: no
  restart, no health check, no confirmation it drew anything.
- **`linux/amd64` is emulation-verified, not supported.**
- **Idle teardown is unverified.** `computer-use.idle-timeout` sweeps an
  idle view on the next `pod start` rather than on a timer, but that
  teardown has not been exercised here. Treat it as documented behaviour,
  not as something this guide confirmed.
- **`pod launch claude` against a computer-use pod is unverified.** It was
  not exercised while writing this guide.
