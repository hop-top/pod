#!/bin/sh
# Launch Chromium on the pod's display.
#
# SANDBOX: OFF, and that is a real cost — read this before reusing the
# image for anything but the showcase.
#
# Chromium's sandbox needs two things a `pod create --provider docker`
# container does not have together:
#
#   1. the setuid helper /usr/lib/chromium/chrome-sandbox, from the
#      chromium-sandbox package — the image installs it, pinned; and
#   2. permission to create user/PID namespaces, which Docker's
#      DEFAULT SECCOMP PROFILE denies.
#
# Both were measured on arm64, not assumed:
#
#   sandbox on, no chromium-sandbox pkg -> "No usable sandbox!", exits 1
#   sandbox on, pkg installed, default seccomp
#       -> "Failed to move to new namespace: ... errno = Operation not
#          permitted", FATAL, exits 133
#   sandbox on, pkg installed, --security-opt seccomp=unconfined
#       -> RUNS, stayed up for the full timeout
#   --no-sandbox, default seccomp
#       -> RUNS, loads pages
#
# So the sandbox is recoverable, but only by running the container
# with `--security-opt seccomp=unconfined`. The docker adapter builds
# its own `docker run` argv and ValidateOverrides rejects any
# docker.* key it does not know; there is no docker.security-opt.
# Under `pod create` today that flag cannot be passed, so --no-sandbox
# is forced rather than preferred.
#
# What that costs: Chromium's renderers lose their privilege
# separation, so a compromise from a hostile page gets the browser
# process's own access to the container instead of being confined to a
# locked-down renderer. The container boundary and the unprivileged
# `pod` user are then the only things between a bad page and the pod.
# Acceptable for a demo browsing known news sites; NOT acceptable for
# browsing arbitrary or untrusted URLs.
#
# To get the sandbox back, run the container yourself with:
#   docker run -d --security-opt seccomp=unconfined pod-showcase:trixie
# and drop --no-sandbox from the flags below.
#
# The other flags:
#   --disable-dev-shm-usage  Docker's default /dev/shm is 64 MB, which
#                            Chromium overruns and then crashes tabs
#                            on. Puts its shared memory on /tmp.
#   --window-position=0,0    Start at the framebuffer origin so the
#                            whole window is inside the viewer's view.
#   --no-first-run et al     Nothing here has a human to answer a
#                            first-run prompt or a default-browser
#                            question.
set -e

: "${DISPLAY:=:1}"
export DISPLAY

url="${1:-https://text.npr.org/}"

exec chromium \
	--no-sandbox \
	--disable-dev-shm-usage \
	--window-position=0,0 \
	--no-first-run \
	--no-default-browser-check \
	--disable-features=Translate \
	"$url"
