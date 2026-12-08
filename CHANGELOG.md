# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- OpenShell adapter (`--provider openshell`, `internal/adapter/openshell`):
  CLI shell-out targeting `openshell` `>= v0.1.10` with sandbox
  lifecycle (`create`/`start`/`stop`/`delete`), exec (`--no-tty
  --no-login-shell`), upload/download, loopback port forwarding
  (`forward service --local 127.0.0.1:<port>`), host-key-pinned
  SSH via `sandbox ssh-config` + `ssh-proxy`, Cedar policy
  (`openshell.cedar_policy`, file or mode-0600 temp file),
  explicit provider binding (`openshell.providers`), template/from
  and gateway overrides, and explicit exclusion of OpenShell
  workspace overrides.
- `pod supervisor up --recreate` and `pod start --recreate`: roll a
  supervisor onto the configured harness image. Removes the stopped
  container only (homes, hsd state and secrets volumes stay); a running
  supervisor is refused (exit 4); `--dry-run` shows the container, both
  image ids and the volumes kept; devcontainer only, and
  `pod start --recreate` on a pod without the supervisor is a usage
  error. Without it an existing container is still reused, and an
  outdated one now prints a one-line note (`--quiet` / `--no-hints`
  silence it).
- `pod supervisor up|down|status`: manual control of a pod's session
  supervisor (write, destructive and read tiers; `--dry-run` on up and
  down; `down` gated by `--confirm`; `status --format json`). Reports
  the container image against the configured image (`outdated`).
  The root command cap is now 13.
- Opt-in supervisor lifecycle: `pod create --supervisor` (or
  `supervisor: true` in a spec file, default off) makes `pod start`
  bring the supervisor up after the adapter start, `pod stop` bring it
  down before, and `pod destroy` release its bridge, registry entry and
  token files. `pod show` reports a `supervisor` block for such pods.
  See [docs/pod/supervisor.md](docs/pod/supervisor.md#control).
- `pod secret set|list|rm`: declared harness secrets for the session
  supervisor. Sources: an aps profile secret or a local 0600 file.
  Written into the sandbox over stdin as a root-owned 0600 file under
  the supervisor state volume (write-if-absent, `--rotate` to
  replace); the session spec carries only the path. Env names are
  allowlisted per harness (refused, not dropped). Rotating logins
  (`~/.claude`, `~/.codex/auth.json`, Keychain, pi/opencode auth) are
  refused as sources. The root command cap is now 12.
- Harness home volumes are prepared (uid 1001, mode 0700, no wipe)
  before the supervisor container starts;
  `DevcontainerConfig.VolumePrefix` for test volumes.
  See [docs/pod/supervisor.md](docs/pod/supervisor.md#credentials).
- Session supervisor seam (`internal/runtime`): start the hsd
  supervisor in a devcontainer (devvm wired, unverified; host only
  with an explicit insecure flag), wait for ready, mint a token to a
  0600 file, bridge its socket over SSH (a detached pod helper runs
  `ssh <host> <hsd bridge>` per connection; no socat, curl or `ssh -L`
  on the pod host) to a 0600 local socket and publish/remove a hop
  service-registry entry (`internal/svcreg`).
  See [docs/pod/supervisor.md](docs/pod/supervisor.md).
- Harness image: supervisor binary (readiness via `hsd ready`, no
  socat), harness account uid 1001, root-only
  `/var/lib/hsd`; `POD_HSD_SRC` points the image build at an hsd
  checkout on the pod host.

- `--note|-n` flag on every state-changing pod subcommand
  (`create`, `destroy`, `stop`, `start`). The value is plumbed
  into ctx via `policy.ContextAttrsKey` so the runtime policy
  engine can read it during pre-event veto.
- `kit/runtime/policy` adoption: pod constructs a single
  in-memory `kit/runtime/bus` per process, attaches it to
  `domain.Service` as the publisher, and subscribes a
  policy.Engine on the veto-able pre-* topics. Default rules:
  - `delete-requires-note` — every pod destroy needs `--note`.
  - `delete-prod-vm-requires-admin` — pods tagged `prod` can only
    be deleted by `principal.role == "admin"`.
  - `cross-region-launch-requires-note` — `pod create --region`
    needs `--note` for the audit trail.
  Default policy file: `$XDG_CONFIG_HOME/pod/policies.yaml`,
  override with `POD_POLICY_FILE`.
- `--region` and repeatable `--tag` flags on `pod create` plus
  `region:` / `tags:` keys in `pod.yaml`. Surfaces in CEL as
  `resource.fields.Spec.Region` and `resource.fields.Spec.Tags`
  for region-gating and prod-VM-protection rules.
- `docs/pod/policies.md` — policy authoring reference, anatomy,
  worked examples (region allow-list, role gating, prod-VM stop
  guard), context vocabulary, exit codes, troubleshooting.
- `docs/pod/policy-migration.md` — ops-facing guide for CI workflow
  updates: `KIT_POLICY_ROLE=cibot`, exception authoring, override
  recipes, incident bypass.
- `docs/pod/cli-reference.md` — per-subcommand flag tables
  including the new `--note` rows.

### Fixed

- Upgrade path of a pod on an older harness image documented
  ([docs/pod/supervisor.md](docs/pod/supervisor.md#upgrading-to-a-new-harness-image)):
  homes from the old image (uid 1000, 0755, nested content) end up
  1001:1001 0700 with content and secrets intact; the supervisor
  container keeps its image until it is removed and started again.
  Covered by an upgrade e2e (`supervisor_e2e` tag).

- DigitalOcean and Hetzner `Create`: current defaults (droplet
  `ubuntu-24-04-x64` / `s-2vcpu-4gb`, server `ubuntu-24.04` / `cx23`
  instead of removed `cx11`/`cx21`; size from CPU/RAM via real slug
  tables), a required `do.ssh_keys` / `hetzner.ssh_keys` with a clear
  error, return only once the VM is ssh-reachable (bounded by
  `*.ready_timeout`, default 5m, cancel-aware, host key pinned; an
  unreachable VM is destroyed), the new id parsed from JSON output
  (it was empty), CLI failures mapped to errors with the provider
  message and a suggested fix, and `Destroy` treating an already-gone
  VM as success.

### Security

- Runloop, Runpod and exe.dev connectors pin SSH host keys per
  instance (trust-on-first-use, `accept-new`) in
  `<state>/ssh/known_hosts/<provider>-<id>` instead of disabling
  host-key checking; a changed key is refused, with the pin file
  named in the error. Destroy (and Runpod stop, which wipes the
  sshd key) deletes the pin after the provider call succeeds.
  exe.dev scp previously carried no host-key options at all.
- The unverified `StrictHostKeyChecking=no` /
  `UserKnownHostsFile=/dev/null` fallback is removed: an
  `SSHConfig` without a pin (SSH-only, SkyPilot alias) adds no
  host-key options, so the user's known_hosts and ssh config
  apply. Generated ssh_config entries no longer write them.

### Changed

- `LifecycleRepository.Update` now dispatches `adapter.Stop`
  / `adapter.Start` on a state-delta (Status flip), so policy
  guards on `kit.runtime.entity.pre_persisted` apply uniformly
  across Create, Delete, Stop, and Start. `internal/cli/stop.go`
  and `internal/cli/start.go` no longer call the adapter directly;
  they flip Status and rely on `Service.Update`.
- Pod CLI exit code 4 reserved for policy denials. Other failures
  continue to exit 1. The numeric code mirrors HTTP 409.

### Note for operators

Default policies block destructive commands without `--note` and
prod-VM deletes for non-admin roles. See
[docs/pod/policy-migration.md](docs/pod/policy-migration.md) for
recipes covering CI workflows, exception authoring, and incident
bypass. Existing CI pipelines that call `pod destroy` MUST add
`--note` and either run as `KIT_POLICY_ROLE=admin` (humans) or
`KIT_POLICY_ROLE=cibot` (with a custom rule that allow-lists the
cibot role).
