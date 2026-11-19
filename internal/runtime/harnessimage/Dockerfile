# Harness image for the pod devcontainer runtime.
#
# One image, four coding-agent harnesses. Self-contained: no COPY or
# ADD, so pod can pipe this file to `docker build -` on the pod host.
# No credentials are baked in; each harness logs in with its own flow
# and keeps its state in a named volume (see docs/pod/devcontainer.md).
#
# Pin rule: every version is exact and was released at least 14 days
# before it was pinned (release date in the comment). Bump together,
# keep the dates current.

# node 24.22.2 (LTS Krypton), released 2026-10-27; image tag pushed
# 2026-11-05. Digest pins the multi-arch index.
FROM node:24.22.2-bookworm-slim@sha256:01d566e8d94d8c619591d78652babfccd3c6992a3dffa9ed5ab39e11cf6c70e9

# Distro packages: versions follow the pinned Debian bookworm base.
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      ca-certificates git openssh-client ripgrep tmux \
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

# Unprivileged user (uid 1000). The base image's `node` user is
# replaced so the name matches the runtime's volume mounts.
# `install -d -o` only chowns the last component, so list every dir
# harnesses write under (opencode needs .local/state, .cache, .config).
RUN userdel -r node \
 && useradd -m -u 1000 -s /bin/bash pod \
 && install -d -o pod -g pod \
      /home/pod/.claude /home/pod/.codex /home/pod/.pi \
      /home/pod/.local /home/pod/.local/share /home/pod/.local/state \
      /home/pod/.local/share/opencode /home/pod/.cache /home/pod/.config \
      /home/pod/work

USER pod
WORKDIR /home/pod/work

# Claude keeps ~/.claude.json inside this dir, so one volume covers
# its whole login state.
ENV CLAUDE_CONFIG_DIR=/home/pod/.claude \
    TERM=xterm-256color

CMD ["sleep", "infinity"]
