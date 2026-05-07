# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `--note|-n` flag on every state-changing pod subcommand
  (`create`, `destroy`, `stop`, `start`). The value is plumbed
  into ctx via `policy.ContextAttrsKey` so the runtime policy
  engine can read it during pre-event veto. (T-1299)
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
  override with `POD_POLICY_FILE`. (T-1300)
- `--region` and repeatable `--tag` flags on `pod create` plus
  `region:` / `tags:` keys in `pod.yaml`. Surfaces in CEL as
  `resource.fields.Spec.Region` and `resource.fields.Spec.Tags`
  for region-gating and prod-VM-protection rules. (T-1300)
- `docs/pod/policies.md` — policy authoring reference, anatomy,
  worked examples (region allow-list, role gating, prod-VM stop
  guard), context vocabulary, exit codes, troubleshooting. (T-1301)
- `docs/pod/policy-migration.md` — ops-facing guide for CI workflow
  updates: `KIT_POLICY_ROLE=cibot`, exception authoring, override
  recipes, incident bypass. (T-1301)
- `docs/pod/cli-reference.md` — per-subcommand flag tables
  including the new `--note` rows. (T-1301)

### Changed

- `LifecycleRepository.Update` now dispatches `adapter.Stop`
  / `adapter.Start` on a state-delta (Status flip), so policy
  guards on `kit.runtime.entity.pre_persisted` apply uniformly
  across Create, Delete, Stop, and Start. `internal/cli/stop.go`
  and `internal/cli/start.go` no longer call the adapter directly;
  they flip Status and rely on `Service.Update`. (T-1305)
- Pod CLI exit code 4 reserved for policy denials. Other failures
  continue to exit 1. The numeric code mirrors HTTP 409. (T-1300)

### Note for operators

Default policies block destructive commands without `--note` and
prod-VM deletes for non-admin roles. See
[docs/pod/policy-migration.md](docs/pod/policy-migration.md) for
recipes covering CI workflows, exception authoring, and incident
bypass. Existing CI pipelines that call `pod destroy` MUST add
`--note` and either run as `KIT_POLICY_ROLE=admin` (humans) or
`KIT_POLICY_ROLE=cibot` (with a custom rule that allow-lists the
cibot role).
