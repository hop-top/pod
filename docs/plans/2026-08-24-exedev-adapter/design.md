# exe.dev adapter (`exedev`)

Author: jadb
Date: 2026-08-24
Status: Draft

## Purpose

Add an `exedev` adapter so pod can provision, list, connect to, and
destroy persistent Linux VMs on [exe.dev](https://exe.dev). exe.dev is
agent-native (real VMs, root-equivalent access, public hostname,
SSH-first) — the same segment as sprites, e2b, daytona, and runloop,
with the thinnest integration surface of any of them: one HTTPS
endpoint for the control plane, plain SSH for the data plane, no
vendor SDK.

Today the only path is manual: create a VM by hand, attach via the
`ssh` adapter with `ssh.host` overrides. The adapter buys lifecycle
automation (create/destroy/restart), discovery, and status.

## Verified surface (probed 2026-08-24)

Live probe against a real account (Individual plan). All lifecycle
verbs support `--json`.

| Operation | Command surface | Observed result |
|-----------|-----------------|-----------------|
| Create | `new --name <n> [--cpu N] [--memory NGB] [--disk NGB] [--image I] [--env K=V]... [--tag t]... --json` | Returns `{vm_name, ssh_host, ssh_port, https_url, proxy_port, ...}`. Synchronous; VM SSH-reachable ~2s after return. Default image `boldsoftware/exeuntu` (Ubuntu 24.04). |
| List | `ls --json` | `{"vms":[{vm_name, status, ssh_host, image, region, allocated_cpus, memory_capacity_bytes, disk_capacity_bytes, created_at, updated_at, ...}]}`. Observed `status: "running"`. |
| Destroy | `rm <name>... --json` | `{"deleted":["<name>"],"failed":[]}` |
| Restart | `restart <name> --json` | `{"status":"restarted","vm_name":"<name>"}`; VM stays `running` in `ls`. |
| Metrics | `stat <name>` | text only, no `--json` observed |
| Guest exec | `ssh <name>.exe.xyz <cmd>` | Direct SSH, port 22, user `exedev` (uid 1000, passwordless sudo, docker group). Auth via the account's SSH keys. |
| Token mint | `ssh-key generate-api-key --label=L --cmds=c1,c2 --exp=30d\|never --json` | `{token: "exe1.<26 chars>", fingerprint, label, expires_at, namespace}`. Token is command-scoped. |
| Port forward | `ssh -L <local>:localhost:<remote> <name>.exe.xyz` | Measured live: HTTP 200 through the tunnel to a server on the VM. Display stack not preinstalled (`xvfb`/`x11vnc` absent) but apt has it, systemd `running`, passwordless sudo. |
| HTTPS API | `POST https://exe.dev/exec`, `Authorization: Bearer exe1.*`, body = the command string | Same JSON as the SSH surface. Bad token → HTTP 401 `{"error":"invalid token"}`. |

Not offered by exe.dev (relevant to the contract): no stop/pause verb,
no per-VM region flag (`set-region` is account-level), no GPU flag.
Names are the identity primitive — there is no separate VM ID.

## Current state (pod)

- 14 providers in `internal/domain/pod.go:50-83`
  (`PodProvider` iota + `podProviderNames`); no `exedev`.
- Adapter contract: `internal/domain/adapter.go:8-26`
  (Create/Destroy/Start/Stop/Connect/Provider). Stop is explicitly
  allowed to be advisory (return nil); Start may no-op.
- Registration: `cmd/pod/main.go` appends adapters guarded by a
  discovery condition. Env-keyed HTTP adapters (e2b `E2B_API_KEY`,
  runloop `RUNLOOP_API_KEY`, sprites `SPRITE_TOKEN`) are the shape to
  copy: env var is the whole condition, both constructor errors
  checked, discover tests pin the outcome (`main.go:163-195`).
- Closest structural siblings: `internal/adapter/runloop/` (HTTP
  client + SSH connector + validate) and `internal/adapter/sshonly/`
  (advisory Stop, ping-verify Start).

## Design decisions

1. **Control plane: HTTPS, not SSH.** All lifecycle calls go through
   `POST https://exe.dev/exec` with a Bearer token and the command
   string as body (e.g. `new --name x --json`). Pure Go `net/http`,
   no ssh binary or agent dependency for lifecycle, deterministic to
   cassette with xrr. The SSH control surface (`ssh exe.dev ...`) is
   the interactive/mint path only.
2. **Discovery: `EXE_DEV_API_KEY` set.** Same shape as e2b/runloop/
   sprites. Setup is one command the docs give verbatim:
   `ssh exe.dev ssh-key generate-api-key --label=pod
   --cmds=new,ls,rm,restart,whoami --exp=never` — minimum scope the
   adapter needs.
3. **Data plane: direct SSH.** Connector = pod's SSH connector at
   `exedev@<name>.exe.xyz:22`, empty KeyPath (account SSH keys / agent
   resolve it — probe confirmed default key auth works with zero
   config). Never the `ssh exe.dev ssh <vm>` relay (extra hop; exe.dev
   itself recommends direct).
4. **ID = vm_name.** exe.dev has no separate ID; names are unique per
   account. `pod` stores `vm_name` as the pod ID. `rename` breaking
   linkage is documented, not defended against (same exposure as
   docker container names).
5. **Start = reachability check.** No start verb upstream; VMs are
   always-on. `Start` mirrors sshonly: confirm the VM exists via
   `ls --json`, return a connector; `ErrNotFound` when absent.
6. **Stop = advisory nil.** No stop verb upstream. `restart` is NOT
   stop (VM returns to `running`) and is not wired to any contract
   verb; expose later via overrides/verbs if wanted.
7. **Region rejected when set.** `PodSpec.Region` non-empty → error
   `exedev: region is account-level; run 'ssh exe.dev set-region'
   and leave region unset`. Silent ignore would lie about placement.
8. **GPUs rejected.** `PodSpec.GPUs.Count > 0` → clear error. No GPU
   surface upstream.
9. **Status mapping.** `"running"` → `StatusRunning`; VM absent from
   `ls` → destroyed/not-found. Other upstream strings were not
   observable in the probe; unknown non-empty statuses map to
   `StatusProvisioning` (conservative: not-yet-running), and the
   mapping function is a single switch with a test enumerating it.
10. **Computer-use: supported, both views.** Terminal view: real
    `SSHConfig` (decision 3) — tmux over SSH, same as sshonly. GUI
    view: connector implements `Forward` as `ssh -L` over the direct
    SSH channel and reports `CanForward` true — measured live
    (2026-08-24: HTTP 200 through an `ssh -L` tunnel to a server on
    the VM), meeting the declared-only-when-measured bar runpod is
    held to. Display stack is not preinstalled in `exeuntu`; the
    adapter guarantees the forward, not the packages (docker's
    documented split) — `exedev.setup_script` is the install hook.
    exe.dev's own `https_url` proxy (VM port 8000) is NOT used for
    the viewer: default-private but account-scoped and
    internet-reachable when shared, the exact property that
    disqualified E2B's hosted view under no-public-ports.

## Contract mapping

| `domain.Adapter` | exe.dev call | Notes |
|------------------|--------------|-------|
| `Create(spec)` | `new ... --json` | Flags from spec (below). Parse `ssh_host`/`ssh_port` from response for the connector. Pod status `StatusRunning` on success (create is synchronous). |
| `Destroy(id, opts)` | `rm <id> --json` | `failed` non-empty or `deleted` missing id → error. Id absent upstream + `opts.Force` → nil (idempotent force-destroy); without Force → error. |
| `Start(id)` | `ls --json` lookup | Exists → connector; absent → `domain.ErrNotFound`. |
| `Stop(id)` | — | Return nil (advisory), per `adapter.go:18`. |
| `Connect(id)` | `ls --json` lookup | Same as Start. |
| `Provider()` | — | `ProviderExeDev` / `"exedev"`. |

### Spec field mapping (Create)

| PodSpec field | Flag | Unset behavior |
|---------------|------|----------------|
| `Name` | `--name` | omit → exe.dev auto-generates; returned `vm_name` becomes ID |
| `CPU` | `--cpu` | omit → server default (2) |
| `RAM` (GB) | `--memory <N>GB` | omit → server default (8GB) |
| `Disk` (GB) | `--disk <N>GB` | omit → plan default (25GB) |
| `Image` | `--image` | omit → `boldsoftware/exeuntu` |
| `EnvVars` | repeated `--env K=V` | omit |
| `Tags` | repeated `--tag` | omit |
| `Region` | — | non-empty → reject (decision 7) |
| `GPUs` | — | count > 0 → reject (decision 8) |
| `ComputerUse` | — | accepted; gates on connector `CanForward` (decision 10), no create-time flag |
| `Storage`, `VLLMBuild` | — | non-zero → reject, unsupported |

Command strings are built with a quoting helper that rejects values
containing whitespace/shell metacharacters rather than escaping them
(the body is parsed server-side as a command line; env values with
spaces are out of scope v1 and error loudly).

### Override keys

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `exedev.setup_script` | string | none | Passed as `--setup-script` on create (≤10KiB, upstream limit) |
| `exedev.comment` | string | none | Passed as `--comment` (≤200 bytes, upstream limit) |

Unknown `exedev.*` keys rejected (sprites `validate.go` pattern).

## Package layout

`internal/adapter/exedev/`, mirroring runloop:

| File | Contents |
|------|----------|
| `adapter.go` | `Adapter` struct, contract methods, status mapping |
| `client.go` | `Client` interface: `Exec(ctx, cmd string) ([]byte, error)` + typed wrappers (`New`, `List`, `Remove`) |
| `httpclient.go` | `NewHTTPClient(token)` → POST `https://exe.dev/exec`, Bearer auth, non-2xx → error with upstream `{"error":...}` text; base URL overridable for tests |
| `connector.go` | SSH connector from `SSHConfig{Host: <ssh_host>, Port: <ssh_port>, User: "exedev"}`; `CanForward` true, `Forward` via `ssh -L` (measured) |
| `validate.go` | spec + override validation (decisions 7-8, override table) |
| `*_test.go` | per file, plus `integration_test.go` gated on `EXE_DEV_API_KEY` |

Touch points outside the package:

| File | Change |
|------|--------|
| `internal/domain/pod.go:62,79` | append `ProviderExeDev` + `"exedev"` (append-only — iota order is persisted state) |
| `internal/domain/pod_test.go:77` | round-trip case |
| `cmd/pod/main.go` | discovery block keyed on `EXE_DEV_API_KEY`, e2b shape, after modal |
| `docs/adapters.md` | `## exe.dev` section: setup (key mint command), usage, override keys, no-stop semantics |
| `.env.example` | `EXE_DEV_API_KEY=` |

## Acceptance criteria

1. `EXE_DEV_API_KEY` set → `pod adapters`/discovery lists `exedev`;
   unset → absent. Discover test pins both.
2. `Create` with Name/CPU/RAM/Disk/Image/EnvVars/Tags builds exactly
   the flag set above (unit test on the command builder, all fields +
   all-unset cases).
3. `Create` returns a pod with `ID == vm_name`, `StatusRunning`, and
   a connector targeting `exedev@<ssh_host>:<ssh_port>`.
4. Non-empty `Region`, `GPUs.Count > 0`, `Storage`, or `VLLMBuild`
   → `Create` errors before any network call. `ComputerUse: true`
   is accepted.
5. `Destroy` on an upstream-missing id: error without Force, nil with
   Force.
6. `Connect`/`Start` on a missing id → `domain.ErrNotFound`.
7. `Stop` returns nil and makes no network call.
8. HTTP 401 surfaces the upstream message
   (`exedev: invalid token`) — not a JSON parse error.
9. Values with shell metacharacters in Name/EnvVars/Tags → build-time
   error, never sent.
10. Connector reports `CanForward() == true`; `Forward` unit-tested
    against a local sshd stub or covered by the integration test
    (tunnel a live port, assert HTTP 200 — the measured probe as a
    repeatable test).
11. `docs/adapters.md` computer-use matrix gains an exe.dev row:
    GUI `Full (ssh -L, measured)`, terminal `Full`.
12. `gofmt` clean, `golangci-lint` (mise-pinned version) clean,
    `go build ./...` via `/usr/bin/env go build -buildvcs=false ./...`.

## Testing plan

| Layer | What | How |
|-------|------|-----|
| Unit | command builder, validate, status map, JSON decode of probe payloads (fixtures verbatim from this doc's probe) | httptest server / table tests |
| Unit | httpclient auth header, error paths (401, non-JSON body, timeout) | httptest |
| Integration | create → ls → connect → destroy round-trip | `integration_test.go`, skipped unless `EXE_DEV_API_KEY` set (runloop pattern) |
| E2E | none new | covered by existing CLI e2e against mock |

## Out of scope

- `cp` (VM fork), `resize`, `share`, `domain`, `pool`/team, Shelley,
  `--prompt`, `--registry-auth`, `--integration` — all real surface,
  none needed for the contract. Fork (`cp`) is the most interesting
  follow-up (snapshot-style workflows).
- Wiring `restart` to a pod verb.
- Per-VM-scoped API keys (they auth the VM's HTTPS proxy, not the
  control plane).
- Handling upstream `rename` drift.

## Rollback

Additive: new package + one enum tail entry + one guarded discovery
block. Revert the PR; no state migration (`ProviderExeDev` is
append-only so existing DB rows are unaffected either way).

## As shipped (2026-08-25 addendum)

Implemented as specified, with four deltas:

1. Status mapping gained an `""` arm → `StatusRunning` (`new`
   responses carry no status; create is synchronous), so Create
   consumes the switch instead of hardcoding.
2. SSH exec/forward paths add `StrictHostKeyChecking=no` +
   `UserKnownHostsFile=/dev/null` (runpod precedent) — fresh VM
   hostnames otherwise hard-fail under `BatchMode=yes`. Exposed by
   the live integration run.
3. `pod adapter install exedev` guidance added
   (`internal/cli/adapter.go`), an e2b-shaped entry the touch-points
   table missed.
4. Control-plane exchanges are additionally cassette-backed
   (`cassette_test.go` + `cassettes/`, xrr `0.1.0-alpha.4`
   test-only, token excluded from fingerprints) — recorded live,
   replayed hermetically. The unit-test rows in the testing plan
   above remain as written.

Live integration measured 2026-08-24: full round-trip 7.9s, HTTP 200
through the `ssh -L` tunnel, not-found after destroy.
