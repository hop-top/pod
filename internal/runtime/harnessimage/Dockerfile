# Harness image for the pod devcontainer runtime.
#
# One image, four coding-agent harnesses plus the session supervisor
# (hsd). The file is piped to `docker build -` on the pod host, so it
# has no build context of its own: the supervisor source comes in as
# the NAMED build context "hsd", a local checkout of the hsd repo:
#
#   docker build --build-context hsd=/path/to/hsd -t <tag> -
#
# pod passes it from POD_HSD_SRC. hsd has no published release yet;
# once it does, replace the two hsd-* stages below with a download of
# the pinned, checksummed release binary and drop the build context.
# No credentials are baked in; each harness logs in with its own flow
# and keeps its state in a named volume (see docs/pod/devcontainer.md).
#
# Pin rule: every version is exact and was released at least 14 days
# before it was pinned (release date in the comment). Bump together,
# keep the dates current.

# Supervisor build stage. golang 1.27.2-bookworm, image pushed
# 2026-10-08; the toolchain hsd's go.mod requires (go1.27.4, released
# 2026-11-02) is fetched by GOTOOLCHAIN. Digest pins the multi-arch
# index. Output is a static binary for the build host's arch.
FROM golang:1.27.2-bookworm@sha256:5cf287a799e6b94384bad13d16b14904c531f51ba65792237e122ce42b392f61 AS hsd-build
ENV GOTOOLCHAIN=go1.27.4 CGO_ENABLED=0 GOFLAGS=-buildvcs=false
WORKDIR /src
COPY --from=hsd . /src
RUN go build -trimpath -ldflags '-s -w' -o /out/hsd ./cmd/hsd

# node 24.22.2 (LTS Krypton), released 2026-10-27; image tag pushed
# 2026-11-05. Digest pins the multi-arch index.
FROM node:24.22.2-bookworm-slim@sha256:01d566e8d94d8c619591d78652babfccd3c6992a3dffa9ed5ab39e11cf6c70e9

# Distro packages: versions follow the pinned Debian bookworm base.
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      ca-certificates curl git openssh-client ripgrep tmux \
 && rm -rf /var/lib/apt/lists/*

# Harnesses, exact pins:
#   @anthropic-ai/claude-code        2.1.318  released 2026-11-03
#   @openai/codex                    0.166.0  released 2026-10-29
#   opencode-ai                      1.19.5   released 2026-10-28
#   @earendil-works/pi-coding-agent  1.5.0    released 2026-11-02
RUN npm install -g --no-audit --no-fund \
      @anthropic-ai/claude-code@2.1.318 \
      @openai/codex@0.166.0 \
      opencode-ai@1.19.5 \
      @earendil-works/pi-coding-agent@1.5.0 \
 && npm cache clean --force

# Account split. The harness runs as `pod`, uid 1001 (the supervisor
# drops harness children to it). The supervisor itself runs as root
# inside the container with the capabilities pod grants at `docker
# run` (setuid, setgid, kill, chown); its state dir /var/lib/hsd is
# root-only (0700), so uid 1001 cannot read the journal or tokens.
# The base image's `node` user is replaced so the name matches the
# runtime's volume mounts. `install -d -o` only chowns the last
# component, so list every dir harnesses write under (opencode needs
# .local/state, .cache, .config). The harness home mount points are
# 0700: Docker re-applies the image directory's mode to an empty
# volume each time a container is created, so a fresh home volume must
# come up 0700 (pod also chowns/chmods non-empty ones before the
# supervisor starts).
RUN userdel -r node \
 && useradd -m -u 1001 -s /bin/bash pod \
 && install -d -o pod -g pod \
      /home/pod/.local /home/pod/.local/share /home/pod/.local/state \
      /home/pod/.cache /home/pod/.config /home/pod/work \
 && install -d -m 0700 -o pod -g pod \
      /home/pod/.claude /home/pod/.codex /home/pod/.pi \
      /home/pod/.local/share/opencode \
 && install -d -m 0700 -o root -g root /var/lib/hsd \
 && install -d -m 0755 -o root -g root /run/hsd

COPY --from=hsd-build /out/hsd /usr/local/bin/hsd
COPY --from=hsd deploy/entrypoint.sh /usr/local/bin/hsd-entrypoint
RUN chmod 0755 /usr/local/bin/hsd /usr/local/bin/hsd-entrypoint

USER pod
WORKDIR /home/pod/work

# Claude keeps ~/.claude.json inside this dir, so one volume covers
# its whole login state.
ENV CLAUDE_CONFIG_DIR=/home/pod/.claude \
    HSD_STATE_DIR=/var/lib/hsd \
    HSD_AGENT_USER=pod \
    TERM=xterm-256color

CMD ["sleep", "infinity"]
