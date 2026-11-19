# ADR-007: Unified `pod launch` Command

**Status**: Accepted
**Date**: 2026-04-13
**Author**: jadb

---

## Decision

`pod launch [tool]` is the single command for attaching any
development tool to a pod. The tool argument determines the
execution path:

| Tool type | Examples | Behavior |
|-----------|----------|----------|
| remote-ide | vscode, cursor, jetbrains, zed | SSH config + remote server + launch |
| local-agent | claude, codex, opencode, aider, pi | Runs on the pod (default); `--local` = port forward + env + local spawn |

## Context

Initially considered separate commands:

- `pod code` for GUI editors
- `pod launch` for CLI AI tools

Realized the user intent is the same: "attach my tool to this
pod." The handler routes based on tool type internally. User
doesn't care about the distinction.

Tool-first signature: `pod launch <tool>`, not
`pod launch <pod> --editor <tool>`. The tool is the subject;
pod and model are context that can be inferred.

## Rejected

- `pod code` — killed; implies only editors, not AI tools.
- Separate `pod code` + `pod launch` — unnecessary split.

## Resolution Logic

`--model` without `--pod`: scan all pods for matching model.
If exactly one pod has it, use it. If multiple, error with
pod list and suggest `--pod`.

## Amendment 2026-11-19: harnesses run on the pod

**Decision.** `pod launch <harness>` (claude, codex, opencode,
aider, pi) runs the harness process on the pod by default.
`--local` keeps the original behaviour: forward the model port,
set the env, spawn on this machine. Remote IDEs and the viewer are
unchanged. Tools without a pod-side form (`ibr`) stay local.

**Rationale.**

- The work belongs next to the pod: its filesystem, GPU, display
  (ADR-014: only pod-side processes drive `DISPLAY`) and network.
- The session survives a closed laptop. It lives in tmux on the
  pod, so a second terminal, the read-only viewer, or a later
  terminal pane attaches to the same process.
- Login happens on the pod with the harness's own CLI flow. Pod
  transports no token, API key or model env to the pod.
- `--local` stays as the escape hatch when a harness has to use
  this machine's files, keys or editor.

**Where it runs: runtimes.** A runtime is a place on the pod that
holds the harness (`internal/runtime`): `host` (the pod host,
inside tmux), `devvm` (a VM on the pod host), `devcontainer` (a
container on the pod host). `host` ships first; the others
register behind the same interface.

Selection, first match wins:

1. `--runtime <name>` forces one. Unavailable or unknown is an
   error with the reason; it never falls back.
2. `launch.runtime` config, same rule.
3. Auto: `devvm`, then `devcontainer`, then `host`, taking the
   first whose probe passes.

`--runtime` with `--local`, or on a non-harness tool, is a usage
error (exit 2).

**Contract.**

- The session is named `pod-<pod>-<tool>`. Re-running reattaches.
- The harness binary must exist inside the runtime. A missing one
  is NOT_FOUND (exit 3) with the fix; pod never installs.
- Interactive terminal: attach over SSH. `--detach`, a non-tty
  stdin or `--format json|yaml` start the session and report the
  attach and view commands (`runtime`, `session`, `reused`,
  `attached`, `attach`, `view`).
- `--dry-run` prints the plan and touches nothing.
- Without an SSH transport (non-SSH adapters) the session starts
  and the attach command is reported for a shell on the pod host.

## Consequences

- One command to learn for all tool types.
- Default tool configurable: `pod config set launch.tool claude`.
- Default runtime configurable: `pod config set launch.runtime host`.
- `pod launch` with no args uses default tool + auto-resolve.
