# `--note|-n` on pod state-changing subcommands

Author: noor
Date: 2026-05-18
Status: Draft

## Purpose

Surface a `--note|-n` flag on every pod state-changing subcommand so:

1. **Policy** (kit/runtime/policy) can read the note via
   `policy.ContextAttrsKey` during pre_validated / pre_persisted veto seams
   and enforce "delete-requires-note"-style rules.
2. **Audit** (downstream subscribers) can read the note from the bus event
   payload without depending on the policy package.

The flag is a string, optional, no default. Empty note must not erase a
caller's existing `policy.ContextAttrsKey` ctx value if one is set upstream.

## Current state

Four of six state-changing subcommands already wire `--note` correctly via
`internal/cli/flags.go` (`addNoteFlag`, `withNoteCtx`):

| Subcommand | `--note` | Service path                    |
|------------|----------|---------------------------------|
| `create`   | ✅       | `Service.Create`                |
| `destroy`  | ✅       | `Service.Delete`                |
| `start`    | ✅       | `Service.Update` (status delta) |
| `stop`     | ✅       | `Service.Update` (status delta) |
| `launch`   | ❌       | `launch.Service.Launch`         |
| `use`      | ❌       | `Repo.SetActive` directly       |

Two remain: `launch` and `use`.

## Scope

In:

1. Add `--note|-n` to `pod launch` and `pod use`.
2. Plumb via `withNoteCtx` so the value lands on
   `ctx[policy.ContextAttrsKey] = {note: <value>}`.
3. Pin `hop.top/kit` to `v0.4.0-alpha.2` in `go.mod`, drop the
   `replace` directive pointing at local kit checkout.
4. Tests asserting:
   - Flag is registered (long + short form) on each subcommand.
   - Non-empty note value reaches ctx as
     `policy.ContextAttrsKey → map[string]any{"note": v}`.
   - Empty note value leaves ctx untouched (no map written).
Out (deferred to the policy-engine and docs work that follows):

- Emitting the note on the bus event payload (`CreateEvent.Note`,
  `DestroyedEvent.Note`, etc.). Current emit path is `policy.ContextAttrsKey`
  only — sufficient for the policy engine. Bus event payload extension is
  a kit/runtime/domain.Service concern, properly handled when policy lands.
  Documented as a known gap below.
- Default `policies.yaml` shipping.
- Docs (`docs/pod/policies.md`, CHANGELOG, cli reference).
- Migration guide for CI consumers.

## Architecture

### Existing plumbing (no change)

```go
// internal/cli/flags.go
func addNoteFlag(cmd *cobra.Command, note *string) {
    cmd.Flags().StringVarP(note, "note", "n", "", noteFlagUsage)
}

func withNoteCtx(ctx context.Context, note string) context.Context {
    if note == "" {
        return ctx
    }
    return context.WithValue(ctx, policy.ContextAttrsKey, map[string]any{
        "note": note,
    })
}
```

Empty-note semantics: the function returns ctx unmodified. This means a
caller-supplied `ContextAttrsKey` is preserved. A policy rule that demands
a note will reach for `context.note`; the CEL evaluator's null-safety
(per kit/runtime/policy contract) handles the absent key as "no note".

### New: `pod launch`

```go
func (a *App) newLaunchCmd() *cobra.Command {
    var note string
    cmd := &cobra.Command{
        Use:   "launch [tool]",
        // ... existing fields ...
        RunE: func(cmd *cobra.Command, args []string) error {
            cmd.SetContext(withNoteCtx(cmd.Context(), note))
            return a.runLaunch(cmd, args)
        },
    }
    // ... existing flag registrations ...
    addNoteFlag(cmd, &note)
    return cmd
}
```

### New: `pod use`

```go
func (a *App) newUseCmd() *cobra.Command {
    var note string
    cmd := &cobra.Command{
        Use:   "use <name>",
        // ... existing fields ...
        RunE: func(cmd *cobra.Command, args []string) error {
            cmd.SetContext(withNoteCtx(cmd.Context(), note))
            return a.runUse(cmd, args)
        },
    }
    addNoteFlag(cmd, &note)
    return cmd
}
```

`pod use` calls `Repo.SetActive` directly (no Service.Update path).
The note still rides on ctx — once policy is wired it can subscribe
to whatever event `SetActive` fires (or `use` is refactored to go
through the service). This change only delivers the ctx contract; the
subscription side belongs to the policy-engine work.

### Kit dependency

Pin a published `hop.top/kit` tag that ships `kit/go/runtime/policy`
and drop any `replace` directive pointing at a local kit checkout, so
pod's build is reproducible from the module proxy alone.

## Testing

Add `internal/cli/cli_test.go` cases (or sibling test files):

1. **`TestLaunchHasNoteFlag`** — `--note` and `-n` both registered.
2. **`TestUseHasNoteFlag`** — `--note` and `-n` both registered.
3. **`TestNoteFlowsToContext`** — invoke `pod create --note "ship-it"` with
   a fake RunE that captures `cmd.Context()`; assert
   `ctx.Value(policy.ContextAttrsKey)` equals `map[string]any{"note": "ship-it"}`.
   Cover one happy-path subcommand; the plumbing is shared, so coverage
   doesn't need to repeat per subcommand.
4. **`TestEmptyNoteLeavesContextClean`** — invoke without `--note`; assert
   `ctx.Value(policy.ContextAttrsKey)` is nil.

Tests use the existing `App` harness from `internal/cli/cli_test.go`.

## Known gap (for the policy-engine work)

`addNoteFlag` writes the note **only** to `ctx[policy.ContextAttrsKey]`.
The bus event payload (`domain.CreateEvent`, `domain.DestroyedEvent`,
etc.) does **not** carry `Note string`.

Implication: a non-policy subscriber (e.g. an audit log that doesn't
import `kit/runtime/policy`) sees the event but not the note. The
policy-engine work must decide whether to:

- Extend each event struct with `Note string`, populated by the service
  layer from `ctx.Value(policy.ContextAttrsKey)`, OR
- Require audit subscribers to also read from ctx (less idiomatic;
  ctx isn't part of the published event).

This is out of scope here but flagged so the policy-engine work
doesn't ship without a decision.

## Acceptance criteria

- [ ] `pod launch --help` shows `--note string, -n string` row.
- [ ] `pod use --help` shows `--note string, -n string` row.
- [ ] `go build -buildvcs=false ./...` succeeds.
- [ ] `go test ./internal/cli/...` passes including the four new cases.
- [ ] `go.mod` pins a published `hop.top/kit` tag; no `replace` directive.
- [ ] No co-author lines, no AI attribution in commits.

## Risks

Low. Two CLI files, one go.mod edit, four tests. The plumbing pattern is
already proven on four other subcommands in the same package.

One non-zero risk: dropping the `replace` directive may surface a
build-time API drift between the previously pinned tag and the target
tag that the local-checkout `replace` was masking. Mitigation: run
`go build ./...` immediately after the go.mod change, before touching CLI
files. If it breaks, the breakage is in the wider pod codebase, not in
this task — escalate and stop.

## Out of scope, explicit

- Verifying the `kit/runtime/domain.Service` adoption refactor — pod is
  already on it.
- Policy engine wiring + default policies.yaml.
- Policy documentation.
