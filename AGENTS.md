# pod

SSH-native GPU pod manager wrapping SkyPilot + vLLM.
Member of hop.top family. See docs/ for full design.

## Quick Ref

- Lang: Go
- CLI: kit/cli — `cli.Root` owns the `*cobra.Command`, so
  `*cobra.Command` values are the kit-native way to add
  subcommands. What is banned is a hand-rolled cobra root, urfave,
  or bypassing kit's helpers (`SetSideEffect`, `SetIdempotency`,
  `Root.Validate`, `output.Render`).
- Config: kit/config
- Logging: kit/log
- Events: kit/bus
- Tests: xrr cassettes + go test
- Build: Taskfile
- Commits: Conventional Commits

## Architecture

```text
cmd/pod/         # entrypoint
internal/
  cli/           # CLI commands + adapter install
  computeruse/   # display stack, viewer sessions, events
  config/        # kit/config wrapper
  model/         # vLLM model management
  ssh/           # SSH client, config, dotfiles, tmux, ports
  ssh/sshtest/   # exported test fakes
  sync/          # file push/pull/watch
  forward/       # port forwarding + auto-detect
  top/           # live resource monitoring
  launch/        # tool launcher (IDE + agent)
  naming/        # dict + format token system
  newsroom/      # showcase topic config -> pod-side ProcessSpec
  domain/        # pod types, adapters, bootstrap
  adapter/       # mock, skypilot, sshonly, daytona, e2b
  spec/          # YAML spec loader
```

## Rules

- MUST use hop.top/kit/* — no vendoring equivalents
- MUST interop w/ wsm, tlc, uhp, usp, asm, eva
- MUST use xrr for integration test cassettes
- MUST use ben for benchmarks
- Files <500 LOC; split when approaching
- `pod` is the noun; never "cluster" or "instance"

## Key Docs

| Doc | Path |
|-----|------|
| CLI design | docs/plans/2026-04-13-cli-design/design.md |
| Story samples | docs/plans/2026-04-13-cli-design/story-samples.md |
| Features | docs/features/ |
| Personas | docs/personas/ |
| User stories | docs/stories/ |
| ADRs | docs/adr/ |
| Open decisions | docs/adr/OPEN-DECISIONS.md |
| Roadmap | docs/ROADMAP.md |
| Changelog | CHANGELOG.md |
| Test fixtures | tests/fixtures/ |

## Commands (top-level)

Registered today — verify against `internal/cli/root.go`
`register()` and `pod capabilities --format json`:

```text
pod create  ps  show  start  stop  destroy  use
pod launch  agent  adapter {install,list}
pod capabilities            # the machine-readable command surface
pod status                  # kit's reserved state-transparency leaf
```

`status` is mounted by `cli.WithStatus`, not by `register()`.
`capabilities` is the deliberate 11th depth-1 verb; kit's default
cap of 10 is raised to 11 in `cli.Config.MaxTopLevelVerbs`.

Designed but not yet registered:

```text
pod ssh  exec  top  sync  forward
pod model {serve,ps,logs,stop}
pod config {init,get,set,list,dict}
pod job {submit,status,logs,cancel}  # deferred
```

## Launch tools

`pod launch <tool>` — see `internal/launch/registry.go`:

```text
local agents  claude  codex  aider  opencode  ibr
remote IDEs   vscode  cursor  jetbrains  zed
viewer        viewer  [--terminal] [--no-open]
```

`viewer` is a tool, never a verb (ADR-014). It has no `--port`:
it opens a forward `pod start` created, so the local port comes
from `computer-use.port`.

Local agents run on the user's machine and cannot draw on the
pod's display; `pod launch <agent>` says so on stderr rather than
exporting a `DISPLAY` that would name the user's own X server.

Drawing on the pod's display needs a process *on* the pod:
`computeruse.DisplayRunner.Start` runs one over
`domain.Connector.Exec` with the live stack's `DISPLAY` exported,
detached so it outlives the call. Internal API, no verb, no tool
kind — `cli.App.StartOnDisplay` is the seam (ADR-014).

## Downstream Docs Gate

On new feature/change, verify these are updated:

- README.md
- docs/stories/ (new or modified story)
- docs/adr/ (if decision changed)
- CHANGELOG.md (when exists)
