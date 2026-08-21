# Showcase pod image: a virtual display, an RFB server, a noVNC
# bridge, and a browser to point at news sites.
#
# `pod create --provider docker --computer-use` runs this image with a
# bare `docker run -d <image>` — no command argument. Two consequences
# shape the whole file:
#
#   1. CMD must block forever, or the container exits before
#      `pod start` can exec into it.
#   2. `pod start` brings the display stack up itself, over
#      `docker exec sh -c`. The image therefore ships the binaries and
#      starts *nothing*. Baking in an Xvnc would give the provisioner
#      a stack it did not create and cannot reap.
#
# Debian trixie is the base because it carries every package the
# preflight probe looks for at a single apt version, so nothing here
# needs a third-party repository or a tarball.
FROM debian:trixie-slim

# Every version is pinned. A showcase whose display stack changes
# under it when upstream moves is worse than no showcase, and apt
# refuses the build outright when a pin is gone rather than silently
# installing something else.
#
# What each pin is for, against internal/computeruse/backend.go:
#
#   tigervnc-standalone-server  Xvnc          tigervnc backend
#   tigervnc-tools              vncpasswd     tigervnc backend
#   tigervnc-common             (config)      pulled in by the above
#   xvfb                        Xvfb          x11vnc backend
#   x11vnc                      x11vnc        x11vnc backend
#   novnc                       novnc_proxy   both backends
#   x11-utils                   xdpyinfo      healthScript, and the
#                                             x11vnc start script's
#                                             wait-for-display loop
#   socat                       socat         the docker connector's
#                                             Forward, container side
#   chromium                    chromium      what the showcase draws
#   chromium-sandbox            chrome-sandbox  the setuid helper the
#                                             sandbox needs; see
#                                             run-chromium.sh for why
#                                             it is installed but not
#                                             usable under the default
#                                             docker seccomp profile
#
# Both backends ship, not just the preferred one: BackendAuto probes
# in preference order and takes the first complete set, so carrying
# both means the image answers `auto`, `tigervnc`, and `x11vnc`.
#
# Two names the probe wants are not where you would guess on Debian:
#
#   vncpasswd    is NOT in tigervnc-common, despite that being the
#                package the preflight's hint names. Debian builds
#                TigerVNC under tigervnc* names — the binary on disk
#                is /usr/bin/tigervncpasswd, in tigervnc-tools — and
#                registers the generic `vncpasswd` name through
#                update-alternatives. Installing tigervnc-tools is
#                what puts /usr/bin/vncpasswd on PATH. (`Xvnc` is the
#                same arrangement over Xtigervnc, but that one comes
#                with the standalone-server package already.)
#
#   novnc_proxy  installs to /usr/share/novnc/utils/novnc_proxy and
#                nothing puts it on PATH, so `command -v novnc_proxy`
#                fails on a stock novnc install. The symlink below is
#                what makes the probe find it.
ARG TIGERVNC_VERSION=1.15.0+dfsg-2.1~deb13u1
ARG TIGERVNC_TOOLS_VERSION=1.15.0+dfsg-2.1~deb13u1
ARG X11VNC_VERSION=0.9.17-1
ARG XVFB_VERSION=2:21.1.16-1.3+deb13u3
ARG NOVNC_VERSION=1:1.6.0-2
ARG SOCAT_VERSION=1.8.0.3-1
ARG CHROMIUM_VERSION=151.0.7922.169-1~deb13u1
ARG X11_UTILS_VERSION=7.7+7

RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      tigervnc-standalone-server=${TIGERVNC_VERSION} \
      tigervnc-common=${TIGERVNC_VERSION} \
      tigervnc-tools=${TIGERVNC_TOOLS_VERSION} \
      xvfb=${XVFB_VERSION} \
      x11vnc=${X11VNC_VERSION} \
      novnc=${NOVNC_VERSION} \
      x11-utils=${X11_UTILS_VERSION} \
      socat=${SOCAT_VERSION} \
      chromium=${CHROMIUM_VERSION} \
      chromium-sandbox=${CHROMIUM_VERSION} \
      ca-certificates \
 && rm -rf /var/lib/apt/lists/*

# Put novnc_proxy on PATH. The preflight probes with `command -v`, so
# a binary the package left outside PATH reads as absent and the pod
# is refused with a NOT_FOUND naming the novnc package it already has.
RUN ln -s /usr/share/novnc/utils/novnc_proxy /usr/local/bin/novnc_proxy

# A non-root user, for two reasons that both bite at runtime.
#
# StateDir is "$HOME/.local/state/pod/computer-use", so every pid file
# and the marker the health probe reads land under whatever HOME the
# exec'd shell has. Running as root would work, but see the second
# reason.
#
# And Chromium's sandbox helper refuses to run as uid 0 outright, so
# root would force --no-sandbox even on a host that could otherwise
# support the sandbox. Running as a normal user keeps that door open
# — see run-chromium.sh for what it takes to walk through it.
RUN useradd --create-home --shell /bin/bash pod
USER pod
WORKDIR /home/pod
ENV HOME=/home/pod

# The display the provisioner defaults to (DefaultDisplay = 1).
# Nothing in the image starts that display; this only saves anyone
# exec'ing in by hand from having to export it.
ENV DISPLAY=:1

COPY --chown=pod:pod run-chromium.sh /usr/local/bin/run-chromium
COPY --chown=pod:pod news-sites.txt /home/pod/news-sites.txt

# Block forever so `docker run -d` leaves a container to exec into.
# `sleep infinity` is the whole job: this image is a place to run
# things, not a service.
CMD ["sleep", "infinity"]
