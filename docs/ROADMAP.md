# Pod Roadmap

0.1 → 0.4: build all v1 features incrementally. 0.4 is
feature-complete but APIs are unstable — early adopters can
use it, feedback shapes the 1.0 lock.

```text
0.1  Skeleton + core lifecycle
0.2  Model management + monitoring
0.3  Developer tooling + sync
0.4  Config system + naming + polish (feature-complete)
───  early adoption window ───
1.0  API lock + stable release
```

---

## 0.1 — Skeleton + Core Lifecycle

Ship: working CLI that provisions and connects to pods.

### Scope

- Project scaffold: Go module, Taskfile, kit/cli, kit/log,
  kit/config wiring
- `pod create [name]` — provision via SkyPilot
  - `--provider`, `--gpus`, `--image`
  - CUDA auto-detect + vLLM install (release only)
  - Auto-generated names (docker dict, `%name%` format)
- `pod destroy <name>` — teardown + cleanup
  - `--force`, `--keep-storage`
- `pod ps` — list pods
  - `--all`, `--format`
- `pod start <name>` / `pod stop <name>` — pause/resume
- `pod use [name]` — switch active pod context
- `pod ssh <name>` — connect with tmux auto-attach
  - Dotfile sync on connect
  - SSH config auto-management
- `pod exec <name> <cmd>` — one-off remote command
- `pod show <name>` — static pod info
  - `--resources`, `--format`

### Stories

US-0101, US-0102, US-0103, US-0104, US-0105, US-0106,
US-0107, US-0115, US-0117

### Exit criteria

- `pod create && pod ssh && pod destroy` works end-to-end
- tmux sessions survive disconnects
- SSH config entries managed automatically

---

## 0.2 — Model Management + Monitoring

Ship: deploy and monitor models on pods.

### Scope

- `pod model serve <model-id>`
  - Template-based defaults for known models
  - `--memory`, `--context`, `--gpus`, `--wait`/`--no-wait`
  - `-- <raw-vllm-args>` passthrough
  - Auto port assignment
  - Startup notification: stream til ready, print snippets
  - Hardware validation (block insufficient GPUs)
- `pod model ps` — list running models + health check
- `pod model logs <model>` — stream with color
  - `--follow`
- `pod model stop [model]` — single or `--all`
- `pod top <name>` — live GPU/CPU/memory utilization
  - `--watch`, `--gpus-only`
- `pod create --storage <mount>` — NFS/network storage
- `pod create --vllm-build <release|nightly|gpt-oss>`
- `pod create --env-sync` — push env vars to remote

### Stories

US-0108, US-0109, US-0110, US-0111, US-0112, US-0113,
US-0114, US-0116, US-0118, US-0119, US-0120, US-0406,
US-0407, US-0408

### Exit criteria

- Known model deploys with zero flag research
- Hardware validation blocks undersized deploys
- `pod model ps` shows health status
- `pod top` shows live GPU utilization

---

## 0.3 — Developer Tooling + Sync

Ship: connect any dev tool to a pod's model or filesystem.

### Scope

- `pod launch [tool]`
  - `--model`, `--pod`, `--dry-run`, `-- <tool-args>`
  - remote-ide path: vscode, cursor, jetbrains, zed
  - local-agent path: claude, codex, opencode, aider
  - Model resolution: scan pods when `--pod` omitted
  - Default tool via config
- `pod agent [name]` — built-in chat with deployed model
  - `--model`, `--context <path>`
- `pod sync <name> push|pull|watch`
- `pod forward <name> <local:remote>`
  - `--auto` — detect common ports
  - `--list` — show active forwards
- Auto port-forwarding on `pod ssh` (configurable)
- Snippet generation on model startup (curl, Python)
- Computer-use as a pod capability
  - `pod create --computer-use`; stack up/down with
    `pod start` / `pod stop`
  - `pod show` reports state + local view URL, read-only
  - `pod launch viewer` — view-only GUI (noVNC over SSH
    forward); `--terminal` for read-only tmux attach
  - `--port`, `--no-open`

### Stories

US-0121, US-0122, US-0123, US-0201, US-0202, US-0203,
US-0204, US-0301, US-0302, US-0303, US-0304, US-0305,
US-0501, US-0502

### Exit criteria

- `pod launch claude --model X` works end-to-end
- `pod launch cursor --pod Y` opens IDE on pod
- `pod sync watch` keeps files in sync < 2s
- `pod forward --auto` detects vLLM/Jupyter/TensorBoard
- `pod create --computer-use` + `pod launch viewer` opens a
  working noVNC view of a running agent pod

---

## 0.4 — Config System + Naming + Polish

Ship: feature-complete; all planned v1 capabilities working.
APIs unstable — early adopters shape the 1.0 lock.

### Scope

- `pod config init|get|set|list`
- `pod config dict list|preview|add|remove`
  - Remote dict install (URL, `gh:` shorthand)
  - All 7 built-in dicts
- Full naming system
  - All 20 format tokens
  - `--dict`, `--fmt` CLI overrides
- `pod create -f <spec.yaml>` — spec file support
  - `models:` array for auto-deploy
  - Flag overrides spec
- hop.top interop wiring
  - wsm event emission
  - tlc task integration
  - uhp lifecycle hooks
  - usp daemon install on pod
  - eva contract validation
  - asm session registration
- All command aliases and short forms
- `pod [name]` implicit SSH shortcut
- Error messages: actionable, suggest next command
- `--format json` on all list/show commands
- xrr cassette coverage for integration tests
- ben benchmarks for critical paths

### Stories

US-0401, US-0402, US-0403, US-0404, US-0405 + all
remaining gaps

### Exit criteria

- All 30 user stories have passing tests
- All commands support `--format json`
- Config system manages naming, tools, env, SSH prefs
- Interop events emitted for wsm/tlc/uhp
- No known P0 bugs

---

## Post-0.4: Early Adoption → 1.0

```text
0.4 → early adopters use it
     → collect feedback on CLI ergonomics, flag naming,
       config keys, output format, error messages
     → breaking changes allowed
1.0 → API lock: command names, flag names, config keys,
       JSON output schema, event schema frozen
     → semver from here
```

### 1.0 lock includes

- Command names + aliases
- Flag names + types
- Config key paths + types
- JSON output schemas
- Event schemas (wsm/uhp/asm)
- Exit codes

### Deferred to post-1.0

- `pod job` (batch job submission)
- Multi-user / team features
- Provider plugins
- TUI dashboard
