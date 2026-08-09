package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
)

// envelope unwraps err into the structured *output.Error the process
// renders, failing the test when err is not envelope-shaped.
func envelope(t *testing.T, err error) *output.Error {
	t.Helper()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var ce interface{ AsCLIError() *output.Error }
	if !errors.As(err, &ce) {
		t.Fatalf("error %v is not a structured envelope", err)
	}
	e := ce.AsCLIError()
	if e == nil {
		t.Fatal("envelope is nil")
	}
	return e
}

// runS executes a command against a fresh app and returns stdout and
// stderr separately plus the raw Execute error. Executing cobra
// directly (not kit's fang wrapper) keeps the returned error
// inspectable as a structured envelope.
func runS(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	app := testApp(t)
	var out, errb bytes.Buffer
	app.Root.Cmd.SetOut(&out)
	app.Root.Cmd.SetErr(&errb)
	app.Root.Cmd.SetArgs(args)
	execErr := app.Root.Cmd.ExecuteContext(context.Background())
	return out.String(), errb.String(), execErr
}

// --- kit contract: the wired tree must pass kit validation ----------

func TestRootPassesKitValidation(t *testing.T) {
	app := testApp(t)
	if err := app.Root.Validate(); err != nil {
		t.Fatalf("kit validation failed: %v", err)
	}
}

// --- unknown commands are usage errors (exit 2) ---------------------

func TestUnknownTopLevelCommandIsUsageError(t *testing.T) {
	stdout, _, err := runS(t, "frobnicate")
	env := envelope(t, err)
	if env.Code != output.CodeUsage || env.ExitCode != 2 {
		t.Fatalf("envelope = %+v, want USAGE/2", env)
	}
	if !strings.Contains(env.Message, "frobnicate") {
		t.Fatalf("message %q lacks failing input echo", env.Message)
	}
	if !strings.Contains(env.Message, "--help") {
		t.Fatalf("message %q lacks corrective --help pointer", env.Message)
	}
	if strings.Contains(stdout, "USAGE") {
		t.Fatal("help must not masquerade as success output on stdout")
	}
}

func TestUnknownAdapterSubcommandIsUsageError(t *testing.T) {
	_, _, err := runS(t, "adapter", "frobnicate")
	env := envelope(t, err)
	if env.Code != output.CodeUsage || env.ExitCode != 2 {
		t.Fatalf("envelope = %+v, want USAGE/2", env)
	}
	if !strings.Contains(env.Message, "pod adapter --help") {
		t.Fatalf("message %q lacks group help pointer", env.Message)
	}
}

// Rejecting unknown commands must not break the bare help paths.
func TestBareRootPrintsHelp(t *testing.T) {
	stdout, _, err := runS(t)
	if err != nil {
		t.Fatalf("bare root: %v", err)
	}
	if !strings.Contains(stdout, "create") {
		t.Fatalf("bare root help missing command listing: %q", stdout)
	}
}

func TestBareAdapterGroupPrintsHelp(t *testing.T) {
	stdout, _, err := runS(t, "adapter")
	if err != nil {
		t.Fatalf("bare adapter group: %v", err)
	}
	if !strings.Contains(stdout, "install") {
		t.Fatalf("adapter group help missing subcommands: %q", stdout)
	}
}

// --- flag errors are usage errors -----------------------------------

func TestUnknownFlagIsUsageError(t *testing.T) {
	_, _, err := runS(t, "ps", "--bogus-flag")
	env := envelope(t, err)
	if env.Code != output.CodeUsage || env.ExitCode != 2 {
		t.Fatalf("envelope = %+v, want USAGE/2", env)
	}
	if !strings.Contains(env.Message, "--help") {
		t.Fatalf("message %q lacks corrective --help pointer", env.Message)
	}
}

// --- declared format contract is enforced ---------------------------

func TestInvalidFormatIsUsageError(t *testing.T) {
	_, _, err := runS(t, "ps", "--format", "xml")
	env := envelope(t, err)
	if env.Code != output.CodeUsage || env.ExitCode != 2 {
		t.Fatalf("envelope = %+v, want USAGE/2", env)
	}
	if !strings.Contains(env.Message, "invalid --format") {
		t.Fatalf("message %q lacks format diagnosis", env.Message)
	}
	if !strings.Contains(env.Message, "json") {
		t.Fatalf("message %q must name the accepted formats", env.Message)
	}
}

func TestWideFormatStillAccepted(t *testing.T) {
	if _, _, err := runS(t, "ps", "--format", "wide"); err != nil {
		t.Fatalf("ps --format wide: %v", err)
	}
}

// --- structured output on read leaves -------------------------------

func TestPsEmptyRendersJSONArray(t *testing.T) {
	stdout, _, err := runS(t, "ps", "--format", "json")
	if err != nil {
		t.Fatalf("ps --format json: %v", err)
	}
	var rows []map[string]any
	if jsonErr := json.Unmarshal([]byte(stdout), &rows); jsonErr != nil {
		t.Fatalf("empty ps stdout not JSON: %v\n%s", jsonErr, stdout)
	}
	if len(rows) != 0 {
		t.Fatalf("expected empty array, got %d rows", len(rows))
	}
}

func TestPsRendersJSONRows(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "row-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create: %v", err)
	}
	out, err := run(t, app, "ps", "--format", "json")
	if err != nil {
		t.Fatalf("ps json: %v", err)
	}
	var rows []struct {
		Name     string `json:"name"`
		Provider string `json:"provider"`
		Status   string `json:"status"`
	}
	if jsonErr := json.Unmarshal([]byte(out), &rows); jsonErr != nil {
		t.Fatalf("ps stdout not JSON: %v\n%s", jsonErr, out)
	}
	if len(rows) != 1 || rows[0].Name != "row-pod" || rows[0].Provider != "mock" {
		t.Fatalf("rows = %+v", rows)
	}
}

// --- corrective not-found envelopes ---------------------------------

func TestShowMissingPodIsNotFound(t *testing.T) {
	_, _, err := runS(t, "show", "warpcore")
	env := envelope(t, err)
	if env.Code != output.CodeNotFound || env.ExitCode != 3 {
		t.Fatalf("envelope = %+v, want NOT_FOUND/3", env)
	}
	if !strings.Contains(env.Message, "warpcore") {
		t.Fatalf("message %q must echo the failing input", env.Message)
	}
	if env.SuggestedFix == "" {
		t.Fatal("envelope lacks a suggested fix")
	}
}

func TestNoActivePodIsNotFound(t *testing.T) {
	_, _, err := runS(t, "show")
	env := envelope(t, err)
	if env.Code != output.CodeNotFound || env.ExitCode != 3 {
		t.Fatalf("envelope = %+v, want NOT_FOUND/3", env)
	}
	if env.SuggestedFix == "" {
		t.Fatal("envelope lacks a suggested fix")
	}
}

func TestAdapterInstallUnknownIsNotFound(t *testing.T) {
	_, _, err := runS(t, "adapter", "install", "warpdrive")
	env := envelope(t, err)
	if env.Code != output.CodeNotFound || env.ExitCode != 3 {
		t.Fatalf("envelope = %+v, want NOT_FOUND/3", env)
	}
	if !strings.Contains(env.Message, "warpdrive") {
		t.Fatalf("message %q must echo the failing input", env.Message)
	}
}

// --- conflict handling on the non-idempotent create -----------------

func TestCreateDuplicateNameIsConflict(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "dup-pod", "--provider", "mock"); err != nil {
		t.Fatalf("first create: %v", err)
	}
	_, err := run(t, app, "create", "dup-pod", "--provider", "mock")
	env := envelope(t, err)
	if env.Code != output.CodeConflict || env.ExitCode != 4 {
		t.Fatalf("envelope = %+v, want CONFLICT/4", env)
	}
	if !strings.Contains(env.Message, "dup-pod") {
		t.Fatalf("message %q must echo the failing input", env.Message)
	}
	if env.SuggestedFix == "" {
		t.Fatal("envelope lacks a suggested fix")
	}
}

// --- previews: dry-run emits a structured plan, writes nothing ------

func TestCreateDryRunEmitsPlanAndWritesNothing(t *testing.T) {
	app := testApp(t)
	out, err := run(t, app,
		"create", "plan-pod", "--provider", "mock", "--dry-run", "--format", "json")
	if err != nil {
		t.Fatalf("create --dry-run: %v", err)
	}
	var plan struct {
		Command string `json:"command"`
		Effects []struct {
			Kind   string `json:"kind"`
			Target string `json:"target"`
		} `json:"effects"`
	}
	if jsonErr := json.Unmarshal([]byte(out), &plan); jsonErr != nil {
		t.Fatalf("preview not JSON: %v\n%s", jsonErr, out)
	}
	if plan.Command != "pod create" {
		t.Fatalf("plan.command = %q", plan.Command)
	}
	if len(plan.Effects) != 1 || plan.Effects[0].Kind != "create" ||
		!strings.Contains(plan.Effects[0].Target, "plan-pod") {
		t.Fatalf("plan effects = %+v", plan.Effects)
	}

	// Nothing may have been written.
	out, err = run(t, app, "ps", "--format", "json")
	if err != nil {
		t.Fatalf("ps after dry-run: %v", err)
	}
	var rows []map[string]any
	if jsonErr := json.Unmarshal([]byte(out), &rows); jsonErr != nil {
		t.Fatalf("ps stdout not JSON: %v\n%s", jsonErr, out)
	}
	if len(rows) != 0 {
		t.Fatalf("dry-run must not create pods, got %d rows", len(rows))
	}
}

func TestDestroyDryRunPreviewsWithoutDeleting(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "keep-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create: %v", err)
	}
	out, err := run(t, app, "destroy", "keep-pod", "--dry-run", "--format", "json")
	if err != nil {
		t.Fatalf("destroy --dry-run: %v", err)
	}
	var plan struct {
		Command string `json:"command"`
		Effects []struct {
			Kind string `json:"kind"`
		} `json:"effects"`
	}
	if jsonErr := json.Unmarshal([]byte(out), &plan); jsonErr != nil {
		t.Fatalf("preview not JSON: %v\n%s", jsonErr, out)
	}
	if plan.Command != "pod destroy" || len(plan.Effects) != 1 ||
		plan.Effects[0].Kind != "delete" {
		t.Fatalf("plan = %+v", plan)
	}
	if out, err = run(t, app, "show", "keep-pod"); err != nil {
		t.Fatalf("pod deleted by dry-run: %v (out=%q)", err, out)
	}
}

func TestUseDryRunDoesNotSwitchActive(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "a-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create a: %v", err)
	}
	if _, err := run(t, app, "create", "b-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create b: %v", err)
	}
	// create sets active; b-pod is now active.
	if _, err := run(t, app, "use", "a-pod", "--dry-run"); err != nil {
		t.Fatalf("use --dry-run: %v", err)
	}
	out, err := run(t, app, "show", "--format", "json")
	if err != nil {
		t.Fatalf("show active: %v", err)
	}
	if !strings.Contains(out, "b-pod") {
		t.Fatalf("dry-run switched the active pod: %s", out)
	}
}

// --- idempotent reapply ---------------------------------------------

func TestUseIdempotentReapply(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "same-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create: %v", err)
	}
	first, err := run(t, app, "use", "same-pod")
	if err != nil {
		t.Fatalf("first use: %v", err)
	}
	second, err := run(t, app, "use", "same-pod")
	if err != nil {
		t.Fatalf("second use: %v", err)
	}
	if first != second {
		t.Fatalf("reapply diverged:\nfirst:  %q\nsecond: %q", first, second)
	}
}

// --- structured success on mutating leaves --------------------------

func TestCreateJSONEmitsPodDoc(t *testing.T) {
	out, _, err := runS(t, "create", "doc-pod", "--provider", "mock", "--format", "json")
	if err != nil {
		t.Fatalf("create --format json: %v", err)
	}
	var doc struct {
		Name   string `json:"name"`
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if jsonErr := json.Unmarshal([]byte(out), &doc); jsonErr != nil {
		t.Fatalf("stdout not JSON: %v\n%s", jsonErr, out)
	}
	if doc.Name != "doc-pod" || doc.ID == "" {
		t.Fatalf("doc = %+v", doc)
	}
}

// --- adapter listing is structured and deterministic ----------------

func TestAdapterListRendersJSON(t *testing.T) {
	out, _, err := runS(t, "adapter", "list", "--format", "json")
	if err != nil {
		t.Fatalf("adapter list --format json: %v", err)
	}
	var rows []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if jsonErr := json.Unmarshal([]byte(out), &rows); jsonErr != nil {
		t.Fatalf("stdout not JSON: %v\n%s", jsonErr, out)
	}
	if len(rows) == 0 {
		t.Fatal("expected adapter rows")
	}
	for i := 1; i < len(rows); i++ {
		if rows[i-1].Name > rows[i].Name {
			t.Fatalf("rows not sorted by name: %+v", rows)
		}
	}
}

// --- capability introspection ---------------------------------------

func TestCapabilitiesRendersJSON(t *testing.T) {
	stdout, _, err := runS(t, "capabilities", "--format", "json")
	if err != nil {
		t.Fatalf("capabilities --format json: %v", err)
	}
	var doc struct {
		Tool          string `json:"tool"`
		SchemaVersion string `json:"schema_version"`
		Leaves        []struct {
			Path       string `json:"path"`
			SideEffect string `json:"side_effect"`
			Idempotent string `json:"idempotent"`
			DryRun     bool   `json:"dry_run_supported"`
		} `json:"leaves"`
	}
	if jsonErr := json.Unmarshal([]byte(stdout), &doc); jsonErr != nil {
		t.Fatalf("stdout not JSON: %v\n%s", jsonErr, stdout)
	}
	if doc.Tool != "pod" {
		t.Fatalf("tool = %q, want pod", doc.Tool)
	}
	if doc.SchemaVersion == "" {
		t.Fatal("schema_version missing")
	}
	byPath := map[string]struct {
		SideEffect string
		DryRun     bool
	}{}
	for _, l := range doc.Leaves {
		byPath[l.Path] = struct {
			SideEffect string
			DryRun     bool
		}{l.SideEffect, l.DryRun}
	}
	for _, want := range []string{
		"pod create",
		"pod destroy",
		"pod ps",
		"pod show",
		"pod start",
		"pod stop",
		"pod use",
		"pod adapter list",
		"pod adapter install",
		"pod launch",
		"pod status",
		"pod capabilities",
	} {
		if _, ok := byPath[want]; !ok {
			t.Errorf("capabilities missing leaf %q", want)
		}
	}
	if got := byPath["pod ps"].SideEffect; got != "read" {
		t.Errorf("ps side_effect = %q, want read", got)
	}
	if got := byPath["pod create"].SideEffect; got != "write" {
		t.Errorf("create side_effect = %q, want write", got)
	}
	if got := byPath["pod destroy"].SideEffect; got != "destructive" {
		t.Errorf("destroy side_effect = %q, want destructive", got)
	}
	if !byPath["pod create"].DryRun {
		t.Error("create must advertise dry-run support")
	}
	if !byPath["pod destroy"].DryRun {
		t.Error("destroy must advertise dry-run support")
	}
}

// --- state transparency ---------------------------------------------

func TestStatusRendersStructured(t *testing.T) {
	stdout, _, err := runS(t, "status", "--format", "json")
	if err != nil {
		t.Fatalf("status --format json: %v", err)
	}
	var doc any
	if jsonErr := json.Unmarshal([]byte(stdout), &doc); jsonErr != nil {
		t.Fatalf("status stdout not JSON: %v\n%s", jsonErr, stdout)
	}
}
