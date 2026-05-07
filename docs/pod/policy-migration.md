# pod — Policy migration guide

Last updated: 2026-05-05

This guide is for **operators and CI maintainers** whose existing
`pod` workflows might be affected by the default policies that ship
with kit/runtime/policy adoption (T-1300).

For the policy authoring reference, see [policies.md](policies.md).

## TL;DR — what changed

Starting with the kit/runtime/policy adoption release, `pod` ships
three default rules that gate state-changing commands:

| Rule | What it requires |
|------|-----------------|
| `delete-requires-note` | `pod destroy` needs `--note <reason>` |
| `delete-prod-vm-requires-admin` | Pods with `Spec.Tags` containing `"prod"` can only be deleted by `principal.role == "admin"` |
| `cross-region-launch-requires-note` | `pod create --region <r>` needs `--note <reason>` |

A denied command exits with **code 4** and a stderr message of the
form `policy "<name>" denied: <message>`.

`pod start`, `pod stop`, default-region `pod create`, and read-only
commands (`pod ps`, `pod show`, `pod use`) are NOT gated by default.

## Will this break my CI?

Run through the checklist below. If every answer is "no" your CI is
unaffected.

| Question | Affected? |
|----------|-----------|
| Does CI run `pod destroy` (or aliases `rm`/`del`)? | Yes — needs `--note` and (for prod-tagged pods) admin role. |
| Does CI run `pod create --region …`? | Yes — needs `--note`. |
| Does CI delete pods that carry the `prod` tag? | Yes — service account needs `KIT_POLICY_ROLE=admin` (or rename the tag, or remove the rule, or both). |
| Does CI rely on `exit 1` for any pod failure? | Maybe — policy denials now exit 4. If your pipeline `set -e`s on any non-zero, you're fine. If it special-cases `1`, switch to a wildcard or detect 4 explicitly. |

## Recipes

### CI: add `--note` to every destructive call

```yaml
# .github/workflows/cleanup.yml
- name: Tear down test pods
  env:
    KIT_POLICY_ROLE: cibot
  run: |
    pod destroy "ci-${GITHUB_SHA::8}" --force \
      --note "ci cleanup for ${GITHUB_REF}"
```

GitLab CI:

```yaml
cleanup:
  variables:
    KIT_POLICY_ROLE: cibot
  script:
    - pod destroy "ci-$CI_COMMIT_SHORT_SHA" --force --note "ci cleanup for $CI_COMMIT_REF_NAME"
```

### CI: declare the bot role

The default rules consult `principal.role` for the prod-VM guard.
When CI runs as a service account, set `KIT_POLICY_ROLE` so the
engine sees a role:

```bash
export KIT_POLICY_ROLE=cibot
```

To allow CI to delete prod-tagged pods, either:

1. Add `cibot` to the allow-list in your override (recommended):

   ```yaml
   policies:
     - name: delete-prod-vm-requires-admin
       on: kit.runtime.entity.pre_persisted
       when: |
         payload.Op != "delete" ||
         !has(resource.fields.Spec.Tags) ||
         !("prod" in resource.fields.Spec.Tags) ||
         principal.role == "admin" ||
         principal.role == "cibot"
       effect: allow
       otherwise: deny
       message: "deleting a prod-tagged pod requires admin or cibot role"
   ```

2. Set `KIT_POLICY_ROLE=admin` (avoid — admin is meant for humans).

### Bypass an exception locally

Sometimes a one-off cleanup needs a relaxed file. Point
`POD_POLICY_FILE` at a local override:

```bash
cat > /tmp/relaxed.yaml <<'EOF'
policies: []
EOF
POD_POLICY_FILE=/tmp/relaxed.yaml pod destroy stuck-pod --force
```

This is **per-invocation** — no env propagation, no global config
touched. Audit logs still capture the command line, so the bypass is
visible in shell history and any wrapper logging.

### Author a per-team override

The recommended path is a checked-in policies file deployed via
config management (Ansible, Chef, Nix, …) to
`$XDG_CONFIG_HOME/pod/policies.yaml` on each workstation / runner.
Adopt the bundled defaults plus your additions:

```bash
# on each runner:
sudo install -d -o $USER ~/.config/pod
cat > ~/.config/pod/policies.yaml <<'EOF'
policies:
  # Bundled defaults — copied from internal/config/policies_default.yaml
  - name: delete-requires-note
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "delete" || context.note != ""'
    effect: allow
    otherwise: deny
    message: "deleting a pod requires --note explaining why"

  - name: delete-prod-vm-requires-admin
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "delete" || !has(resource.fields.Spec.Tags) || !("prod" in resource.fields.Spec.Tags) || principal.role == "admin" || principal.role == "cibot"'
    effect: allow
    otherwise: deny
    message: "deleting a prod-tagged pod requires admin or cibot role"

  - name: cross-region-launch-requires-note
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "create" || !has(resource.fields.Spec.Region) || resource.fields.Spec.Region == "" || context.note != ""'
    effect: allow
    otherwise: deny
    message: "creating a pod with --region requires --note for the audit trail"

  # Team additions:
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
EOF
```

After deploying, run any `pod` command — boot succeeds when the
file parses, fails loud otherwise so an ops mistake is caught
immediately.

### Disable enforcement temporarily (incident response)

```bash
echo 'policies: []' > /tmp/empty.yaml
POD_POLICY_FILE=/tmp/empty.yaml pod destroy locked-pod --force
```

Document the override in the incident report — the absence of a
policy file in the standard location is itself an audit signal.

## Authoring exceptions

When a default rule blocks a legitimate workflow, the recommended
order is:

1. **Tag the pod differently.** If a pod isn't really `prod`, drop
   the tag at create time — the `delete-prod-vm-requires-admin`
   rule won't match.
2. **Add a narrower exception** to your override file, scoped by
   tag, name pattern, or principal:

   ```yaml
   - name: delete-test-region-no-note
     on: kit.runtime.entity.pre_persisted
     when: |
       payload.Op != "delete" ||
       !has(resource.fields.Spec.Region) ||
       resource.fields.Spec.Region != "test"
     effect: allow
     otherwise: allow   # pass through to delete-requires-note
   ```

   Order matters when paired with `effect: deny` rules — kit applies
   **deny-overrides** so a separate `deny` rule still wins. Use a
   pure `effect: allow` with `otherwise: allow` to short-circuit a
   default rule's deny path is NOT possible — author a replacement
   instead.

3. **Replace the default.** Author a rule with the same `name` as
   the default and looser semantics. The user file completely
   replaces the bundled YAML — there is no merge — so a same-name
   rule wins by virtue of being the only one.

## Verifying your policy file

Validate before deploying:

```bash
POD_POLICY_FILE=/path/to/policies.yaml pod ps
```

`ps` is read-only so it doesn't trigger any rule. Boot still loads
the YAML, compiles every CEL expression, and surfaces compile errors
with the offending policy name. If `pod ps` succeeds, the file is
valid.

For per-rule testing, use the test override path:

```bash
echo '{"name":"my-pod","provider":"mock","tags":["prod"]}' > /tmp/spec.json
# (write equivalent yaml + run pod create -f spec.yaml --dry-run)
```

…or write a Go test against `internal/cli` — see
`internal/cli/policy_safety_test.go` for the pattern.

## Cross-references

- [policies.md](policies.md) — authoring reference, anatomy,
  examples
- kit ADR 0008 — engine semantics, expression vocabulary, deny-
  overrides composition
- `internal/config/policies_default.yaml` — the bundled rules
- `internal/cli/policy.go` — bootstrap, env override, principal
  resolver
