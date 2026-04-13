# pod

SSH-native GPU pod manager wrapping SkyPilot + vLLM.
Member of hop.top family. See docs/ for full design.

## Quick Ref

- Lang: Go
- CLI: kit/cli (NOT cobra/urfave)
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
  config/        # kit/config wrapper
  model/         # vLLM model management
  ssh/           # SSH client, config, dotfiles, tmux, ports
  ssh/sshtest/   # exported test fakes
  sync/          # file push/pull/watch
  forward/       # port forwarding + auto-detect
  top/           # live resource monitoring
  launch/        # tool launcher (IDE + agent)
  naming/        # dict + format token system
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

```text
pod create  ps  show  start  stop  destroy
pod use  ssh  exec  top  sync  forward
pod launch  agent
pod model {serve,ps,logs,stop}
pod config {init,get,set,list,dict}
pod job {submit,status,logs,cancel}  # deferred
```

## Downstream Docs Gate

On new feature/change, verify these are updated:

- README.md
- docs/stories/ (new or modified story)
- docs/adr/ (if decision changed)
- CHANGELOG.md (when exists)
