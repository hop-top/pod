# Showcase pod image

The container image behind the computer-use showcase: an assistant
browses news sites on a pod's virtual display while the owner watches
view-only through a forwarded noVNC viewer.

This is the *pod* image — what `pod create --provider docker
--computer-use` runs. It carries the display stack; it does not start
it. `pod start` brings the stack up itself over `docker exec`, so
baking in a running Xvnc would hand the provisioner a stack it did not
create and cannot reap.

## What the assistant actually is

**A scripted browse-and-record loop. There is no model in it.**

`news-assistant` walks a fixed list of URLs in a fixed order, leaves
each page on the pod's display for a fixed dwell, and appends the page's
window title to a notes file. It does not read the pages, rank them,
summarise them, follow links, search, or decide anything. "Assistant"
here means *a process that gathers on your behalf while you watch* —
not an autonomous agent, and not an LLM.

That is deliberate and it is the honest description. The showcase exists
to demonstrate **the pod mechanism** — a process running on the pod,
drawing on a virtual display, watched live and view-only through a
forwarded noVNC viewer. Swapping the scripted loop for a model-driven
one changes nothing about that mechanism, which is exactly why the
mechanism is worth showing on its own. Do not describe this demo as
autonomous intelligence; it is a browser on a timer.

What a reader *does* get to change without touching code is the topic
configuration — see below.

## Topic configuration

`topics.yaml` is the answer to "what news do I care about". It is data:
`internal/newsroom` parses it, and nothing about it is compiled in.

```yaml
settings:
  dwell_seconds: 12
  rounds: 1
  user_agent: "pod-showcase-newsroom/0.1 (+https://github.com/hop-top/pod)"
  respect_robots: true

topics:
  - name: technology
    match: [tech, software, ai]
    sources:
      - https://news.ycombinator.com/
```

| Field | Meaning |
|---|---|
| `settings.dwell_seconds` | Seconds per page. Doubles as the rate limit. Floor of 5; a lower value is **refused**, not clamped. |
| `settings.rounds` | Passes over the source list. 1..20. |
| `settings.user_agent` | Sent on every request, robots.txt included. |
| `settings.respect_robots` | `true`. `false` is refused — the key exists to be read, not switched off. |
| `topics[].name` | Labels the topic in the notes. Unique. |
| `topics[].match` | Keywords. **Documentation only** — the scripted assistant does not filter on them. Kept because a smarter assistant would need exactly this field. |
| `topics[].sources` | URLs to visit, in order. Each must appear in `news-sites.txt`. |

`match` being inert is the one place the schema is ahead of the
behaviour, and it is called out rather than hidden: a config field that
looks like it does something and does not is worse than one documented
as a placeholder.

Sources are validated against `news-sites.txt`, so pointing the browser
at a new host takes a deliberate edit of **both** files. A typo in one
cannot widen what the showcase reaches.

## Being a good web citizen

This browses other people's servers. What that costs, mechanically:

- **robots.txt is checked before every navigation**, once per host, with
  the showcase's own User-Agent. A disallowed source is skipped and
  recorded as `SKIPPED ... robots.txt`, not browsed anyway.
- **`Crawl-delay` overrides the configured dwell when it is slower.**
  Hacker News asks for 30 seconds and gets 30, even though `dwell_seconds`
  is 12. Not in RFC 9309, but it is how these sites actually state a
  rate they accept, and ignoring a published limit is not citizenship.
- **One navigation per source per dwell**, enforced with `sleep`, so the
  request rate is bounded by construction rather than by intent.
- **A real, contactable User-Agent** on every request.
- **The source list is small, stable, and checked.**

That last point removed half the original list. Every entry in
`news-sites.txt` was fetched and read on 2026-08-21 from the pod itself:

| Source | robots.txt says | Verdict |
|---|---|---|
| `news.ycombinator.com` | allows `/`, `Crawl-delay: 30` | kept, delay honoured |
| `lite.cnn.com` | no robots.txt (HTTP 404) | kept — RFC 9309 reads an unavailable file as unrestricted |
| `legiblenews.com` | disallows only `/articles/` | kept, front page permitted |
| `apnews.com` | bare `Disallow:` plus specific paths | kept, `/` permitted |
| `lobste.rs` | `User-agent: * / Disallow: /` | **removed** |
| `text.npr.org` | `User-agent: * / Disallow: /` | **removed** |

`lobste.rs` and `text.npr.org` were in the first draft of this showcase
and are gone because they say not to. The assistant would have skipped
them at runtime regardless — that is how the two were found — but
shipping a list that is half unreachable would make the demo look broken
and would misrepresent what those sites permit.

## How the assistant reaches the pod

**It is baked into the image at build time.** `docs/adr/OPEN-DECISIONS.md`
left "Agent provisioning on the pod" open when the exec path landed; this
is the answer for the scripted case.

| Question | Answer here |
|---|---|
| How does it get onto the pod? | `COPY` in the Dockerfile, at build time |
| Whose credentials does it run under? | the image's own unprivileged `pod` user; none of the operator's credentials reach the pod |
| What starts it? | `cli.App.StartOnDisplay` → `computeruse.DisplayRunner.Start` → `domain.Connector.Exec`, detached |

Baking beats the alternatives for a script that ships with the image:

- **vs. `Connector.Upload` at start** — uploading makes the assistant a
  runtime dependency of the *operator's* filesystem. A pod nobody had
  uploaded to would have a display and nothing to draw on it, and which
  version was on the pod would depend on who ran the command last.
- **vs. writing it with `Exec`** — a script materialised by
  heredoc through the detach shell is quoting-fragile and invisible to
  the image's version pinning.

In the image it is pinned next to the Chromium it drives, and the
preflight `command -v` contract extends to it for free.

**What this does not close.** The open question also asks about *an
agent binary the operator builds themselves* — something not shippable
in the image, plausibly carrying the operator's own credentials. This
showcase does not answer that: nothing here uploads, and nothing here
establishes whose credentials a user-supplied agent would run under. The
entry stays open for that half.

## Running it

Against a pod, once `pod start` has the display stack up, the assistant
is started through the internal seam rather than a verb (ADR-014's
top-level budget is full at 11/11):

```go
cfg, err := newsroom.Parse(topicsYAML, newsroom.ParseSourceList(sitesTxt))
spec, err := cfg.Spec()
proc, err := app.StartOnDisplay(ctx, podName, spec)
```

`StartOnDisplay` resolves the pod, refuses one with no computer-use
capability or no live stack, and execs the command detached with the
live stack's `DISPLAY` exported. The rendered command is:

```sh
/usr/local/bin/news-assistant --sources '/home/pod/news-sites.txt' \
  --dwell 12 --rounds 1 \
  --user-agent 'pod-showcase-newsroom/0.1 (+https://github.com/hop-top/pod)'
```

Then watch it with `pod launch viewer`.

### The aps profile

The assistant has an identity of its own — a collaborator responsible
for gathering news on topics its owner follows. Created with:

```sh
aps profile create newsroom \
  --display-name "Newsroom (News-Gathering Assistant)" \
  --email "newsroom@hop-top.dev"
```

Isolation is **`process`**, which is what `aps profile create` defaults
to and what this needs. `process` injects the profile's environment;
`container` would add a Docker sandbox, and that is redundant here
because the thing being isolated *already* runs in a container on the
pod, reached over `Connector.Exec`. Paying for a second layer of
container isolation around the local process that merely *asks* for the
remote one to start would isolate the wrong side. Verified with:

```sh
aps profile show newsroom     # isolation.level: process
aps run newsroom -- <cmd>
```

## What the assistant is not

Worth stating plainly, because a demo invites generous readings:

- it does not read or summarise article text — only the window title;
- `match` keywords do not filter anything;
- nothing supervises it. `DisplayRunner.Start` detaches and walks away:
  no restart, no health check, no confirmation it drew anything;
- each navigation opens a **new tab** rather than replacing the current
  one, so tabs accumulate over a run. Cosmetic at 4 sources and 1 round;
  visible if you raise `rounds`.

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

Also present for the assistant: `curl` (fetches robots.txt before
anything is browsed) and `xdotool` (waits for the browser window and
reads its title). Without `xdotool` the readiness wait cannot tell a
started browser from a starting one, and a navigation sent too early
starts a *second* browser instead of steering the first.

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
| `curl` | `8.14.1-2+deb13u4` |
| `xdotool` | `1:3.20160805.1-5.1` |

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

**`linux/arm64`: verified on native hardware.** Built and exercised
on Docker 29.4.0.

**`linux/amd64`: verified under emulation only.** Built with
`--platform linux/amd64` on the same arm64 host and exercised there:
every pinned version resolved for amd64, the image reports
`amd64/linux` and the container `x86_64`, `command -v` found all nine
binaries for *both* backends, Xvnc came up at 1280x800 depth 24, RFB
answered `RFB 003.008`, noVNC returned HTTP 200 for `/vnc.html`, and
Chromium rendered a live news page.

That is the software and the package pins proven, not the platform:
everything above ran under QEMU translation, and nothing here has been
run on native amd64 hardware. Treat amd64 as emulation-verified rather
than supported until someone runs it on a real x86-64 machine.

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
- Chromium loads a live news page on `:1`

### The assistant, end to end

Run on m3 (Docker 29.4.0, `linux/arm64`) on 2026-08-21, against the
image built from this directory. The stack was brought up with the
*rendered* scripts — `tigerVNCBackend.start` and
`computeruse.detachScript`, printed from the packages themselves rather
than transcribed — so what ran is what `pod` sends.

- `command -v` finds all nine binaries the showcase needs, including
  `news-assistant` at `/usr/local/bin/news-assistant`
- the health probe returns `1 5901 6080`
- the detach script returns **immediately** (exit 0) with the assistant
  still running — PID recorded in `news-assistant.pid`
- while it browsed: RFB answered `RFB 003.008` on 5901 and noVNC
  returned `HTTP 200 text/html` for `/vnc.html` on 6080, so a viewer
  could have watched the run live
- `/proc/net/tcp` shows both listeners on `0100007F` (127.0.0.1), state
  `0A`; `docker port` lists nothing published
- a framebuffer capture during the run shows AP News rendered full-size
  on `:1`, with tabs for the three sources already visited

A full round, from the run's own notes file:

```text
13:28:59Z round1 https://news.ycombinator.com/  Hacker News - Chromium
13:29:11Z round1 https://lite.cnn.com/          Breaking News, Latest News and Videos | CNN - Chromium
13:29:24Z round1 https://legiblenews.com/       Thursday, August 20, 2026 • Legible News - Chromium
13:29:36Z round1 https://apnews.com/            Associated Press News: ... | AP News - Chromium
```

The 30-second gap before the first entry and 12 seconds between the rest
is Hacker News's `Crawl-delay: 30` being honoured over the configured
12-second dwell.

Two bugs were found by running this rather than reasoning about it, and
both are fixed:

- `xdotool getactivewindow` goes through `_NET_ACTIVE_WINDOW`, which
  only a window manager sets. There is none on the pod, so every title
  came back empty — a failure that reads as a working demo in the log
  until someone looks at the log. Enumerating windows by class needs no
  WM and is what the script does now.
- the Chromium flags were held in a shell string that had to be
  word-split at the call site. The default User-Agent contains spaces,
  so `(+https://github.com/hop-top/pod)` arrived as a positional
  argument — a second URL — and the browser navigated to it. The title
  read `(+https - Chromium`. The flags are a function now, so each
  stays one argument.

### Not verified

- **`linux/amd64`** — nothing here has been run there.
- **The assistant under a real `pod create` / `pod start` / `pod launch
  viewer` sequence.** The pod-side scripts were rendered from the
  packages and executed verbatim over `docker exec`, and
  `TestSpecIsAcceptedByTheDisplayRunner` drives the rendered spec
  through `DisplayRunner.Start` against a fake transport — but the
  end-to-end CLI path was not exercised.
- **noVNC rendering in a browser.** The endpoint was proven to serve
  `/vnc.html` and RFB to answer; nobody connected a viewer and looked at
  pixels through it. The framebuffer capture was taken with `import` on
  the pod, not through noVNC.
- **`import` (ImageMagick) is not in the image.** It was installed into
  the throwaway verification container to take that capture. Do not
  expect it on a pod.
- **The robots.txt parser is a small subset of RFC 9309** — first
  matching group, `Disallow` prefixes, `Crawl-delay`. It handles what
  these four sites publish. It is not a general parser, though it errs
  toward skipping: an unparseable or unreachable file ends in "do not
  browse" rather than "go ahead".
