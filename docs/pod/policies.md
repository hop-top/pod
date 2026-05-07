# pod — Policies

Last updated: 2026-05-05

`pod` uses kit's runtime policy engine
(`hop.top/kit/go/runtime/policy`) to gate state changes. Policies are
declarative YAML rules, compiled once at boot, and evaluated
synchronously on every veto-able pre-event. A denial vetoes the
change BEFORE the cloud adapter runs — so a vetoed `pod destroy`
spends zero cloud budget.

For engine semantics, expression vocabulary, deny-overrides
composition, and worked examples see kit ADR-0008
(`docs/adr/0008-kit-runtime-policy-engine.md` in the kit repo). This
doc covers pod-specific adoption only.

See also: [policy-migration.md](policy-migration.md), the ops-facing
guide for CI workflow updates.

## Default policies

`pod` ships three rules — all conservative because pod operates on
production cloud infrastructure:

```yaml
policies:
  - name: delete-requires-note
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "delete" || context.note != ""'
    effect: allow
    otherwise: deny
    message: "deleting a pod requires --note explaining why"

  - name: delete-prod-vm-requires-admin
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "delete" || !has(resource.fields.Spec.Tags) || !("prod" in resource.fields.Spec.Tags) || principal.role == "admin"'
    effect: allow
    otherwise: deny
    message: "deleting a prod-tagged pod requires admin role"

  - name: cross-region-launch-requires-note
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "create" || !has(resource.fields.Spec.Region) || resource.fields.Spec.Region == "" || context.note != ""'
    effect: allow
    otherwise: deny
    message: "creating a pod with an explicit --region requires --note for the audit trail"
```

Effect:

- `pod destroy <name>` without `--note` → exit 4.
- `pod destroy <name>` on a pod tagged `prod` while
  `KIT_POLICY_ROLE != "admin"` → exit 4 even with `--note`.
- `pod create --region <r>` without `--note` → exit 4.
- `pod create` (default region), `pod start`, `pod stop` are NOT
  gated by default. Adopters opt in by adding rules — see Examples.

```text
$ pod destroy my-vm --force
Error: policy "delete-requires-note" denied: deleting a pod requires --note explaining why
$ echo $?
4

$ pod destroy my-vm --force --note "decom-001"
Pod "my-vm" destroyed
```

## Where the policy file lives

| Resolution order | Source |
|------------------|--------|
| 1 | `$POD_POLICY_FILE` env var (used by tests + CI) |
| 2 | `$XDG_CONFIG_HOME/pod/policies.yaml` (Linux: `~/.config/pod/policies.yaml`; macOS: `~/Library/Application Support/pod/policies.yaml`) |

On first boot, `pod` seeds option 2 from the bundled default if the
file is missing or empty. **Existing non-empty user files are never
clobbered.** Edit the file in place to extend or override.

If seeding fails (read-only home, etc.) and `$POD_POLICY_FILE` is
unset, pod falls back to the embedded default — enforcement still
applies.

The bundled default lives at `internal/config/policies_default.yaml`
in the pod source tree.

## Anatomy of a pod policy

```yaml
policies:
  - name: <unique-string>          # for error messages + logs
    on: <kit-topic>                # see "Available topics" below
    when: <CEL expression>         # evaluated per matching event
    effect: allow | deny           # outcome when `when` is true
    otherwise: allow | deny        # outcome when `when` is false
    message: <string>              # surfaced via PolicyDeniedError
```

Both `effect` and `otherwise` are required — no implicit defaults.

When multiple policies match a single event, kit applies
**deny-overrides**: ANY policy resolving to `deny` wins, and the
first denying policy's message is surfaced. See ADR-0008 §8.

## Available topics

`pod` publishes one topic via the `Pod` `domain.Service`:

| Topic | When it fires | pod commands that publish |
|-------|--------------|---------------------------|
| `kit.runtime.entity.pre_persisted` | After validation, before LifecycleRepository writes (i.e. before the cloud API call) | `pod create`, `pod destroy`, `pod stop`, `pod start` |

`kit.runtime.state.pre_transitioned` and
`kit.runtime.entity.pre_validated` are valid kit topics but pod does
not publish them yet. Writing a policy on those topics is not an
error — it loads, compiles, never matches, never fires.

## Available context attributes

The CEL `when` expression sees five bindings (see ADR-0008 §4):

| Binding | Type | Notes for pod |
|---------|------|---------------|
| `payload.Op` | string | `"create"` \| `"update"` \| `"delete"`. JSON-marshaled with capital `Op`, NOT `op` — match exactly |
| `payload.EntityID` | string | Pod ID once minted by the adapter (empty during create, populated after) |
| `payload.Phase` | string | `"pre_validated"` or `"pre_persisted"`. pod fires `"pre_persisted"` for every veto-able op |
| `resource.fields.*` | dyn | Validated `Pod` entity fields. See "Resource fields" below |
| `principal.id` | string | From `KIT_POLICY_ROLE` env or `$USER` (kit's `DefaultPrincipalResolver`) |
| `principal.role` | string | From `KIT_POLICY_ROLE` env var. Empty when unset |
| `principal.source` | string | `env` \| `none` |
| `context.note` | string | Value passed via `--note|-n` on `create` / `destroy` / `stop` / `start` |

### Resource fields

`resource.fields` is the validated `domain.Pod` entity,
JSON-round-tripped to a CEL map. Keys are Go field names (capital,
NOT JSON-style snake_case) because `domain.Pod` does not declare
explicit `json:` tags today.

For `Pod` (`internal/domain.Pod`):

| Field | CEL key | Example |
|-------|---------|---------|
| ID | `ID` | `"pod-01abc"` |
| Name | `Name` | `"trainer-1"` |
| Status | `Status` | `1` (Running), `2` (Stopped). Numeric — see below |
| Active | `Active` | `true` \| `false` |
| Spec.Provider | `Spec.Provider` | `0` (skypilot), `1` (ssh), … numeric |
| Spec.Name | `Spec.Name` | matches `Name` after Bootstrap |
| Spec.Region | `Spec.Region` | `"us-central1"`, `"fsn1"`, `""` for default |
| Spec.Tags | `Spec.Tags` | `["prod", "training"]` |
| Spec.Image | `Spec.Image` | `"nvidia/cuda:12"` |
| Spec.GPUs.Type | `Spec.GPUs.Type` | `"A100"` |
| Spec.GPUs.Count | `Spec.GPUs.Count` | `8` |
| CreatedAt | `CreatedAt` | RFC3339 timestamp |
| UpdatedAt | `UpdatedAt` | RFC3339 timestamp |

`Status` and `Spec.Provider` marshal as integers because they are Go
`iota`-defined enums without `MarshalJSON`. The numeric mapping:

| Code | Status | Provider |
|------|--------|----------|
| 0 | Provisioning | skypilot |
| 1 | Running | ssh |
| 2 | Stopped | mock |
| 3 | Destroyed | daytona |
| 4 | (n/a) | e2b |
| 5 | (n/a) | docker |
| 6 | (n/a) | digitalocean |
| 7 | (n/a) | hetzner |
| 8 | (n/a) | gcp |
| 9 | (n/a) | aws |

Adopters who prefer string comparisons can build a custom rule with
the numeric value directly: `resource.fields.Status == 2` for
"stopped".

### Critical: CEL fails closed on missing fields

CEL raises `no such key` when reading an absent map key. **Always
use `has(resource.fields.<key>)` before reading optional fields**
that may not appear on every entity.

```yaml
# WRONG — breaks if a pod has no Spec.Tags:
when: '"prod" in resource.fields.Spec.Tags'

# RIGHT — guard with has():
when: '!has(resource.fields.Spec.Tags) || !("prod" in resource.fields.Spec.Tags)'
```

All three default rules use `has()` for this reason.

## Examples

### Region gating: deny launches outside an allow-list

```yaml
policies:
  - name: region-allowlist
    on: kit.runtime.entity.pre_persisted
    when: |
      payload.Op != "create" ||
      !has(resource.fields.Spec.Region) ||
      resource.fields.Spec.Region == "" ||
      resource.fields.Spec.Region in ["us-central1", "us-east1", "europe-west1"]
    effect: allow
    otherwise: deny
    message: "region must be one of: us-central1, us-east1, europe-west1"
```

### Role-based access: only :admin can delete

```yaml
policies:
  - name: delete-admin-only
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "delete" || principal.role == "admin"'
    effect: allow
    otherwise: deny
    message: "only role:admin may delete pods"
```

```bash
$ KIT_POLICY_ROLE=admin pod destroy my-vm --force --note "audit"
Pod "my-vm" destroyed
```

### Prod-VM protection: deny stop on prod-tagged pods

Useful where stopping a prod pod has SLO impact equal to deleting
it.

```yaml
policies:
  - name: stop-prod-requires-admin
    on: kit.runtime.entity.pre_persisted
    when: |
      payload.Op != "update" ||
      !has(resource.fields.Status) ||
      resource.fields.Status != 2 ||
      !has(resource.fields.Spec.Tags) ||
      !("prod" in resource.fields.Spec.Tags) ||
      principal.role == "admin"
    effect: allow
    otherwise: deny
    message: "stopping a prod-tagged pod requires admin role"
```

`Status == 2` is the integer code for `StatusStopped` — see the
table above. `payload.Op == "update"` matches because Stop flows
through `Service.Update` after T-1305.

### Audit-only: log everything, deny nothing

A no-op rule still surfaces in error logs and bus subscribers; pair
with a fan-out subscriber for SIEM ingestion.

```yaml
policies:
  - name: audit-all-mutations
    on: kit.runtime.entity.pre_persisted
    when: 'true'
    effect: allow
    otherwise: allow
```

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | General error (validation, repo, adapter) |
| 4 | Policy denial (`PolicyDeniedError`) |

The `Code 4` mapping mirrors HTTP 409 Conflict. CI workflows that
need to react differently to policy denials than to other errors can
match on the exit code and parse the `policy "<name>" denied:` prefix
of the stderr message.

## Troubleshooting

### "policy %q: 'on' %q not a veto-able topic"

You wrote a policy on a topic kit doesn't enumerate as veto-able.
Allowed topics today:

- `kit.runtime.state.pre_transitioned`
- `kit.runtime.entity.pre_validated`
- `kit.runtime.entity.pre_persisted`

Pod publishes only `kit.runtime.entity.pre_persisted`. Rules on the
others compile and load — they just never match.

### "no such key: <X>"

CEL hit a missing map key. Wrap the access in `has()`:

```yaml
when: 'has(resource.fields.X) && resource.fields.X == "y"'
```

### "policy 'X': duplicate name"

Every policy needs a unique name across the file. Rename one.

### Boot fails with "policy: build engine"

The CEL compiler rejected an expression. The error message includes
the offending policy name and the underlying CEL parse error. Run
`pod` once with `POD_POLICY_FILE=/dev/null` to confirm the bundled
default still loads — useful for ruling out core-engine bugs vs
policy-author errors.

### A non-default rule is not firing

Check `payload.Op`. Pod uses Go's default JSON marshaller, so the
key is capitalised (`Op`, NOT `op`). The same applies to `Phase`
and entity fields (`Status`, `Spec.Region`, etc.).

## Operator notes

- Pod is a CLI process — there is no daemon. Each invocation
  re-loads the YAML and re-builds the engine. There is no live-reload
  story; ops simply re-run the command.
- Engine compile errors are loud at boot. A single bad rule fails
  the entire CLI; partial-load is by design (see ADR-0008 §6).
- Policy denials are NOT logged to a sink by default — pod is
  user-interactive. Adopters who need an audit trail wire a bus
  subscriber on `kit.runtime.entity.pre_persisted` with a
  `kit/runtime/bus.SubscribeAsync` and ship to syslog / S3 / etc.
- The principal resolver is `kit.DefaultPrincipalResolver` — ID from
  `$USER`, role from `KIT_POLICY_ROLE`. aps-aware extension is a
  follow-up; until it lands, CI workflows MUST set
  `KIT_POLICY_ROLE=cibot` (or whatever role the rules expect).
  See [policy-migration.md](policy-migration.md).
