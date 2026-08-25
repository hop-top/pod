# T-1299: pod `--note|-n` Flag Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add `--note|-n` to `pod launch` and `pod use` (the two state-changing subcommands still missing it), and pin `hop.top/kit` to `v0.4.0-alpha.2` dropping the local `replace` directive.

**Architecture:** Reuse the existing `addNoteFlag` + `withNoteCtx` helpers in `internal/cli/flags.go`. Each new subcommand registers the flag and wraps `RunE` so the note value lands on `ctx[policy.ContextAttrsKey] = {"note": v}` before the existing handler runs. Empty notes leave ctx untouched.

**Tech Stack:** Go 1.26.1, cobra, hop.top/kit v0.4.0-alpha.2, hop.top/kit/go/runtime/policy.

**Spec:** `docs/plans/2026-05-18-pod-note-flag/design.md`

---

## File Map

- **Modify** `internal/cli/launch.go` — add `--note|-n` flag + ctx plumbing.
- **Modify** `internal/cli/use.go` — same.
- **Modify** `internal/cli/cli_test.go` — four new tests (or one new test file if preferred).
- **Modify** `go.mod` — pin `hop.top/kit v0.4.0-alpha.2`, drop `replace`.
- **Modify** `go.sum` — refreshed by `go mod tidy`.

No new files. No package-level changes.

---

## Pre-flight

- [ ] **Step 0.1: Confirm working tree is clean**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && git status --short`
Expected: empty output. If not, stop and surface what's uncommitted.

- [ ] **Step 0.2: Confirm baseline build + tests pass**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go build -buildvcs=false ./... && /usr/bin/env go test ./internal/cli/...`
Expected: build succeeds; tests pass. (Use `/usr/bin/env go`, not rtk-wrapped, per workspace memory — rtk masks Go build failures.)

If baseline fails, stop. We don't add work on top of broken main.

---

## Task 1: Pin kit v0.4.0-alpha.2, drop `replace`

**Files:**
- Modify: `go.mod`
- Modify: `go.sum`

- [ ] **Step 1.1: Edit `go.mod` — update version line**

Open `go.mod`. Find the line:

```
	hop.top/kit v0.3.0-alpha.1
```

Replace with:

```
	hop.top/kit v0.4.0-alpha.2
```

- [ ] **Step 1.2: Edit `go.mod` — remove `replace` directive**

In the same file, find and delete this line (and the surrounding blank line if it leaves a stray gap):

```
replace hop.top/kit => /Users/jadb/.w/ideacrafterslabs/kit/hops/main
```

- [ ] **Step 1.3: Refresh go.sum**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go mod tidy`
Expected: no error; `go.sum` updated with `hop.top/kit v0.4.0-alpha.2` lines.

If `go mod tidy` errors with "module not found" or similar, **stop and surface the error** — the tag may not be published to the proxy yet. Do not silently fall back to `replace`.

- [ ] **Step 1.4: Verify build**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go build -buildvcs=false ./...`
Expected: succeeds.

If it fails with API drift errors (renamed symbols, changed signatures in kit), **stop** — that's a separate task. Surface the failing symbols and ask before proceeding.

- [ ] **Step 1.5: Verify tests still pass**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go test ./internal/cli/...`
Expected: same passing set as Step 0.2.

- [ ] **Step 1.6: Commit**

```bash
cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main
git add go.mod go.sum
git commit -m "build(deps): pin hop.top/kit to v0.4.0-alpha.2 (T-1299)"
```

---

## Task 2: TDD `--note` on `pod launch` — failing test first

**Files:**
- Modify: `internal/cli/cli_test.go`

- [ ] **Step 2.1: Add the failing test**

Append this test to `internal/cli/cli_test.go` (after `TestUseRequiresArg`, the current last test):

```go
func TestLaunchHasNoteFlag(t *testing.T) {
	app := testApp(t)
	cmd, _, err := app.Root.Cmd.Find([]string{"launch"})
	if err != nil {
		t.Fatalf("find launch cmd: %v", err)
	}

	if cmd.Flags().Lookup("note") == nil {
		t.Error("expected --note flag on launch")
	}
	if cmd.Flags().ShorthandLookup("n") == nil {
		t.Error("expected -n shorthand on launch")
	}
}
```

- [ ] **Step 2.2: Run the test — expect FAIL**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go test ./internal/cli/ -run TestLaunchHasNoteFlag -v`
Expected: FAIL. Failure message will be one of "expected --note flag on launch" / "expected -n shorthand on launch".

If it passes, the flag was wired silently elsewhere — stop and re-read `launch.go` before continuing.

---

## Task 3: Wire `--note` into `pod launch`

**Files:**
- Modify: `internal/cli/launch.go`

- [ ] **Step 3.1: Edit `internal/cli/launch.go` — update `newLaunchCmd`**

Find the function `func (a *App) newLaunchCmd() *cobra.Command {`. Currently:

```go
func (a *App) newLaunchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "launch [tool]",
		Short: "Attach a dev tool to a running pod",
		Long: `Launch connects a development tool to a pod+model.

For remote IDEs (vscode, cursor, jetbrains, zed): updates
SSH config, installs remote server, and opens the IDE.

For local agents (claude, codex, aider, opencode): forwards
the model port, sets env vars, and spawns the process.

Use --dry-run to preview steps without executing.`,
		Args: cobra.MaximumNArgs(1),
		RunE: a.runLaunch,
	}

	cmd.Flags().String(
		"model", "",
		"target model name (resolves pod automatically)",
	)
	cmd.Flags().String(
		"pod", "",
		"explicit pod name",
	)
	cmd.Flags().Bool(
		"dry-run", false,
		"print launch plan without executing",
	)

	return cmd
}
```

Replace the whole function with:

```go
func (a *App) newLaunchCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "launch [tool]",
		Short: "Attach a dev tool to a running pod",
		Long: `Launch connects a development tool to a pod+model.

For remote IDEs (vscode, cursor, jetbrains, zed): updates
SSH config, installs remote server, and opens the IDE.

For local agents (claude, codex, aider, opencode): forwards
the model port, sets env vars, and spawns the process.

Use --dry-run to preview steps without executing.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runLaunch(cmd, args)
		},
	}

	cmd.Flags().String(
		"model", "",
		"target model name (resolves pod automatically)",
	)
	cmd.Flags().String(
		"pod", "",
		"explicit pod name",
	)
	cmd.Flags().Bool(
		"dry-run", false,
		"print launch plan without executing",
	)
	addNoteFlag(cmd, &note)

	return cmd
}
```

Two changes: (1) `RunE` becomes a closure that stuffs note into ctx before calling `a.runLaunch`; (2) `addNoteFlag(cmd, &note)` registers the flag.

- [ ] **Step 3.2: Run the test — expect PASS**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go test ./internal/cli/ -run TestLaunchHasNoteFlag -v`
Expected: PASS.

- [ ] **Step 3.3: Run full cli package tests — expect PASS**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go test ./internal/cli/`
Expected: all tests pass (no regression).

- [ ] **Step 3.4: Commit**

```bash
cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main
git add internal/cli/launch.go internal/cli/cli_test.go
git commit -m "feat(cli): add --note|-n to pod launch (T-1299)"
```

---

## Task 4: TDD `--note` on `pod use` — failing test first

**Files:**
- Modify: `internal/cli/cli_test.go`

- [ ] **Step 4.1: Add the failing test**

Append to `internal/cli/cli_test.go`:

```go
func TestUseHasNoteFlag(t *testing.T) {
	app := testApp(t)
	cmd, _, err := app.Root.Cmd.Find([]string{"use"})
	if err != nil {
		t.Fatalf("find use cmd: %v", err)
	}

	if cmd.Flags().Lookup("note") == nil {
		t.Error("expected --note flag on use")
	}
	if cmd.Flags().ShorthandLookup("n") == nil {
		t.Error("expected -n shorthand on use")
	}
}
```

- [ ] **Step 4.2: Run the test — expect FAIL**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go test ./internal/cli/ -run TestUseHasNoteFlag -v`
Expected: FAIL.

---

## Task 5: Wire `--note` into `pod use`

**Files:**
- Modify: `internal/cli/use.go`

- [ ] **Step 5.1: Edit `internal/cli/use.go` — update `newUseCmd`**

Replace the whole `newUseCmd` function. Current:

```go
func (a *App) newUseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "use <name>",
		Short: "Set the active pod",
		Long: `Use sets the active pod context. Subsequent commands
that accept an optional name argument will default to this pod.`,
		Args: cobra.ExactArgs(1),
		RunE: a.runUse,
	}
}
```

Replace with:

```go
func (a *App) newUseCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "use <name>",
		Short: "Set the active pod",
		Long: `Use sets the active pod context. Subsequent commands
that accept an optional name argument will default to this pod.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runUse(cmd, args)
		},
	}
	addNoteFlag(cmd, &note)
	return cmd
}
```

- [ ] **Step 5.2: Run the test — expect PASS**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go test ./internal/cli/ -run TestUseHasNoteFlag -v`
Expected: PASS.

- [ ] **Step 5.3: Run full cli package tests**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go test ./internal/cli/`
Expected: all pass.

- [ ] **Step 5.4: Commit**

```bash
cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main
git add internal/cli/use.go internal/cli/cli_test.go
git commit -m "feat(cli): add --note|-n to pod use (T-1299)"
```

---

## Task 6: TDD note → ctx contract (happy path)

**Files:**
- Modify: `internal/cli/cli_test.go`

These tests assert the actual semantic — that the note value reaches ctx
under `policy.ContextAttrsKey`. They cover the shared `withNoteCtx` helper
end-to-end via the cobra command graph.

- [ ] **Step 6.1: Add the failing test**

Append to `internal/cli/cli_test.go`. This test installs a capturing
PreRunE on the `use` command, then invokes it and inspects the captured
ctx.

```go
func TestNoteFlowsToContext(t *testing.T) {
	app := testApp(t)

	// Pre-create a pod so `use` has something to point at.
	if _, err := run(t, app,
		"create", "ctx-target",
		"--provider", "mock",
	); err != nil {
		t.Fatalf("create: %v", err)
	}

	useCmd, _, err := app.Root.Cmd.Find([]string{"use"})
	if err != nil {
		t.Fatalf("find use: %v", err)
	}

	var captured context.Context
	originalRunE := useCmd.RunE
	useCmd.RunE = func(cmd *cobra.Command, args []string) error {
		captured = cmd.Context()
		return originalRunE(cmd, args)
	}
	t.Cleanup(func() { useCmd.RunE = originalRunE })

	if _, err := run(t, app, "use", "ctx-target", "--note", "ship-it"); err != nil {
		t.Fatalf("use: %v", err)
	}

	val := captured.Value(policy.ContextAttrsKey)
	if val == nil {
		t.Fatal("expected ContextAttrsKey on ctx; got nil")
	}
	m, ok := val.(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any; got %T", val)
	}
	if m["note"] != "ship-it" {
		t.Errorf("expected note=ship-it, got %v", m["note"])
	}
}
```

You will also need to add two imports to the top of `cli_test.go` if not
already present:

```go
"github.com/spf13/cobra"
"hop.top/kit/go/runtime/policy"
```

- [ ] **Step 6.2: Run the test — expect PASS**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go test ./internal/cli/ -run TestNoteFlowsToContext -v`
Expected: PASS. (The plumbing was added in Task 5; this test verifies the contract.)

If it fails with `m["note"] != "ship-it"`, the ctx threading is broken. Inspect `withNoteCtx` and the cobra `SetContext` call site.

---

## Task 7: TDD empty-note contract

**Files:**
- Modify: `internal/cli/cli_test.go`

- [ ] **Step 7.1: Add the failing test**

Append to `internal/cli/cli_test.go`:

```go
func TestEmptyNoteLeavesContextClean(t *testing.T) {
	app := testApp(t)

	if _, err := run(t, app,
		"create", "no-note-target",
		"--provider", "mock",
	); err != nil {
		t.Fatalf("create: %v", err)
	}

	useCmd, _, err := app.Root.Cmd.Find([]string{"use"})
	if err != nil {
		t.Fatalf("find use: %v", err)
	}

	var captured context.Context
	originalRunE := useCmd.RunE
	useCmd.RunE = func(cmd *cobra.Command, args []string) error {
		captured = cmd.Context()
		return originalRunE(cmd, args)
	}
	t.Cleanup(func() { useCmd.RunE = originalRunE })

	// No --note flag this time.
	if _, err := run(t, app, "use", "no-note-target"); err != nil {
		t.Fatalf("use: %v", err)
	}

	if val := captured.Value(policy.ContextAttrsKey); val != nil {
		t.Errorf("expected nil ContextAttrsKey for empty note; got %v", val)
	}
}
```

- [ ] **Step 7.2: Run the test — expect PASS**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go test ./internal/cli/ -run TestEmptyNoteLeavesContextClean -v`
Expected: PASS. (The existing `withNoteCtx` short-circuits on `note == ""`.)

- [ ] **Step 7.3: Run full pod test suite**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go test ./...`
Expected: all pass. This is the wider regression check.

- [ ] **Step 7.4: Commit**

```bash
cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main
git add internal/cli/cli_test.go
git commit -m "test(cli): assert --note flows to ctx under policy.ContextAttrsKey (T-1299)"
```

---

## Task 8: Smoke test via real binary

**Files:** none.

This task confirms `--help` output reflects the new flag — the kind of
thing a downstream cli-reference doc generator will pick up.

- [ ] **Step 8.1: Build binary**

Run: `cd /Users/jadb/.w/ideacrafterslabs/pod/hops/main && /usr/bin/env go build -buildvcs=false -o /tmp/pod-bin ./cmd/pod`
Expected: succeeds, produces `/tmp/pod-bin`.

- [ ] **Step 8.2: Inspect launch --help**

Run: `/tmp/pod-bin launch --help`
Expected output (excerpt): a row showing `-n, --note string` with the help text "Reason note (recorded for audit; future policies may require it)".

- [ ] **Step 8.3: Inspect use --help**

Run: `/tmp/pod-bin use --help`
Expected output (excerpt): same `-n, --note string` row.

- [ ] **Step 8.4: Clean up**

Run: `rm /tmp/pod-bin`

No commit — this task is verification only.

---

## Task 9: Update tlc — mark T-1299 done

**Files:** none in repo; tlc DB state change only.

- [ ] **Step 9.1: Transition T-1299 through in_progress to done**

Per memory: tlc TODO→DONE is blocked; must transition through in_progress
(`feedback_use_tlc_not_fs.md`, `project_tlc_status_workflow_guard.md`).

The pod tasks live in `hop-top/tlc` project, DB at
`/Users/jadb/.w/ideacrafterslabs/tlc/.tlc/db.sqlite`. Use `-C` to target it.

Run:

```bash
tlc task update T-1299 --status in_progress -C /Users/jadb/.w/ideacrafterslabs/tlc
tlc task update T-1299 --status done -C /Users/jadb/.w/ideacrafterslabs/tlc
```

Expected: each command exits 0.

If `--status` is rejected, fall back to the documented `tlc` verbs — run
`tlc task update --help -C /Users/jadb/.w/ideacrafterslabs/tlc` and use
whichever flag the help describes. Don't edit the SQLite DB directly.

- [ ] **Step 9.2: Verify**

Run: `tlc task show T-1299 -C /Users/jadb/.w/ideacrafterslabs/tlc | head -5`
Expected: Status shows `Done` (or equivalent terminal label).

---

## Wrap-up

After Task 9:

- `--note|-n` registered on all 6 state-changing subcommands.
- Note value flows to `ctx[policy.ContextAttrsKey] = {"note": v}` for non-empty values.
- Empty note leaves ctx untouched.
- `hop.top/kit` pinned to `v0.4.0-alpha.2`, no `replace` directive.
- 4 new tests; full test suite green.
- T-1299 marked done in tlc.

Five commits total (Task 1, Task 3, Task 5, Task 7, plus tlc state outside repo).

---

## Self-review summary

- **Spec coverage:** all acceptance criteria mapped to tasks. Bus-event-payload extension is explicitly out of scope per spec.
- **Placeholders:** none — every code change shows full code.
- **Type consistency:** `withNoteCtx`, `addNoteFlag`, `policy.ContextAttrsKey`
  referenced identically across tasks.
- **Risk gates:** Task 1 has explicit stop-and-surface conditions for `go mod tidy`
  failure and API drift; Task 2 has stop-condition if test passes unexpectedly.
