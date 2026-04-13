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
| local-agent | claude, codex, opencode, aider | Port forward + env + spawn |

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

## Consequences

- One command to learn for all tool types.
- Default tool configurable: `pod config set launch.tool claude`.
- `pod launch` with no args uses default tool + auto-resolve.
