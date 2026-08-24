package cli_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/output"
	"hop.top/kit/go/runtime/policy"
	"hop.top/pod/internal/adapter/mock"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
	"hop.top/pod/tests/testutil"
)

// testApp creates an App backed by a temporary SQLite DB and
// mock adapter.
func testApp(t *testing.T) *cli.App {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	adapter := mock.New(nil, nil)
	comp, err := domain.Bootstrap(dbPath, nil, adapter)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	return cli.New(comp)
}

// run executes a command and returns stdout + stderr.
func run(t *testing.T, app *cli.App, args ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	app.Root.Cmd.SetOut(&buf)
	app.Root.Cmd.SetErr(&buf)
	app.Root.Cmd.SetArgs(args)
	err := app.Root.Cmd.ExecuteContext(context.Background())
	return buf.String(), err
}

func TestCreateDryRun(t *testing.T) {
	app := testApp(t)
	out, err := run(t, app,
		"create", "test-pod",
		"--provider", "mock",
		"--gpu", "A100",
		"--dry-run",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "Dry run") {
		t.Errorf("expected dry run output, got: %s", out)
	}
	if !strings.Contains(out, "test-pod") {
		t.Errorf("expected pod name in output, got: %s", out)
	}
}

func TestCreateDefaultProvider(t *testing.T) {
	app := testApp(t)

	// With only mock registered, default provider should work.
	out, err := run(t, app, "create", "default-pod")
	if err != nil {
		t.Fatalf("create error: %v", err)
	}
	if !strings.Contains(out, "default-pod") {
		t.Errorf("expected pod name, got: %s", out)
	}
}

func TestCreateAndPs(t *testing.T) {
	app := testApp(t)

	// Create a pod.
	out, err := run(t, app,
		"create", "my-pod",
		"--provider", "mock",
	)
	if err != nil {
		t.Fatalf("create error: %v", err)
	}
	if !strings.Contains(out, "my-pod") {
		t.Errorf("expected pod name, got: %s", out)
	}

	// List pods.
	out, err = run(t, app, "ps")
	if err != nil {
		t.Fatalf("ps error: %v", err)
	}
	if !strings.Contains(out, "my-pod") {
		t.Errorf("expected pod in list, got: %s", out)
	}
	if !strings.Contains(out, "mock") {
		t.Errorf("expected provider in list, got: %s", out)
	}
}

func TestShowPod(t *testing.T) {
	app := testApp(t)

	_, err := run(t, app,
		"create", "show-pod",
		"--provider", "mock",
	)
	if err != nil {
		t.Fatalf("create error: %v", err)
	}

	// Show by name.
	out, err := run(t, app, "show", "show-pod")
	if err != nil {
		t.Fatalf("show error: %v", err)
	}
	if !strings.Contains(out, "show-pod") {
		t.Errorf("expected pod name, got: %s", out)
	}
	if !strings.Contains(out, "running") {
		t.Errorf("expected status, got: %s", out)
	}
}

func TestShowJSON(t *testing.T) {
	app := testApp(t)

	_, err := run(t, app,
		"create", "json-pod",
		"--provider", "mock",
	)
	if err != nil {
		t.Fatalf("create error: %v", err)
	}

	out, err := run(t, app,
		"show", "json-pod",
		"--format", "json",
	)
	if err != nil {
		t.Fatalf("show json error: %v", err)
	}
	if !strings.Contains(out, `"name"`) {
		t.Errorf("expected JSON key, got: %s", out)
	}
}

func TestShowYAML(t *testing.T) {
	app := testApp(t)

	_, err := run(t, app,
		"create", "yaml-pod",
		"--provider", "mock",
	)
	if err != nil {
		t.Fatalf("create error: %v", err)
	}

	out, err := run(t, app,
		"show", "yaml-pod",
		"--format", "yaml",
	)
	if err != nil {
		t.Fatalf("show yaml error: %v", err)
	}
	if !strings.Contains(out, "name:") {
		t.Errorf("expected YAML key, got: %s", out)
	}
}

func TestUsePod(t *testing.T) {
	app := testApp(t)

	_, err := run(t, app,
		"create", "ctx-pod",
		"--provider", "mock",
	)
	if err != nil {
		t.Fatalf("create error: %v", err)
	}

	out, err := run(t, app, "use", "ctx-pod")
	if err != nil {
		t.Fatalf("use error: %v", err)
	}
	if !strings.Contains(out, "Active pod: ctx-pod") {
		t.Errorf("expected active message, got: %s", out)
	}

	// Show without name should resolve active.
	out, err = run(t, app, "show")
	if err != nil {
		t.Fatalf("show active error: %v", err)
	}
	if !strings.Contains(out, "ctx-pod") {
		t.Errorf("expected active pod in show, got: %s", out)
	}
}

func TestStopAndStart(t *testing.T) {
	app := testApp(t)

	_, err := run(t, app,
		"create", "lifecycle-pod",
		"--provider", "mock",
	)
	if err != nil {
		t.Fatalf("create error: %v", err)
	}

	out, err := run(t, app, "stop", "lifecycle-pod", "--note", "ci")
	if err != nil {
		t.Fatalf("stop error: %v", err)
	}
	if !strings.Contains(out, "stopped") {
		t.Errorf("expected stopped message, got: %s", out)
	}

	out, err = run(t, app, "start", "lifecycle-pod", "-n", "resume")
	if err != nil {
		t.Fatalf("start error: %v", err)
	}
	if !strings.Contains(out, "started") {
		t.Errorf("expected started message, got: %s", out)
	}
}

func TestDestroyPod(t *testing.T) {
	app := testApp(t)

	_, err := run(t, app,
		"create", "doomed-pod",
		"--provider", "mock",
	)
	if err != nil {
		t.Fatalf("create error: %v", err)
	}

	out, err := run(t, app,
		"destroy", "doomed-pod",
		"--force",
	)
	if err != nil {
		t.Fatalf("destroy error: %v", err)
	}
	if !strings.Contains(out, "destroyed") {
		t.Errorf("expected destroyed message, got: %s", out)
	}
}

func TestCreateFromSpecFile(t *testing.T) {
	dir := t.TempDir()
	specFile := filepath.Join(dir, "pod.yaml")
	content := testutil.LoadFixtureBytes(
		t, "specs/cli-create.yaml",
	)
	if err := os.WriteFile(specFile, content, 0o644); err != nil {
		t.Fatalf("write spec: %v", err)
	}

	app := testApp(t)
	out, err := run(t, app, "create", "-f", specFile)
	if err != nil {
		t.Fatalf("create from file error: %v", err)
	}
	if !strings.Contains(out, "file-pod") {
		t.Errorf("expected file-pod, got: %s", out)
	}
}

// activeSpec fetches the spec the CLI actually persisted.
func activeSpec(t *testing.T, app *cli.App) domain.PodSpec {
	t.Helper()
	pod, err := app.Comp.Repo.GetActive(context.Background())
	if err != nil {
		t.Fatalf("GetActive: %v", err)
	}
	return pod.Spec
}

func TestCreateComputerUseFlag(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app,
		"create", "display-pod",
		"--provider", "mock",
		"--computer-use",
	); err != nil {
		t.Fatalf("create error: %v", err)
	}
	if !activeSpec(t, app).ComputerUse {
		t.Error("ComputerUse = false, want true")
	}
}

func TestCreateComputerUseDefaultsOff(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app,
		"create", "plain-pod",
		"--provider", "mock",
	); err != nil {
		t.Fatalf("create error: %v", err)
	}
	if activeSpec(t, app).ComputerUse {
		t.Error("ComputerUse = true, want false")
	}
}

func TestCreateComputerUseFromSpecFile(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{
			name: "spec file alone declares it",
			want: true,
		},
		{
			name: "flag reinforces spec file",
			args: []string{"--computer-use"},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			specFile := filepath.Join(t.TempDir(), "pod.yaml")
			content := testutil.LoadFixtureBytes(
				t, "specs/computer-use.yaml",
			)
			if err := os.WriteFile(
				specFile, content, 0o644,
			); err != nil {
				t.Fatalf("write spec: %v", err)
			}

			app := testApp(t)
			args := append(
				[]string{"create", "-f", specFile}, tt.args...,
			)
			if _, err := run(t, app, args...); err != nil {
				t.Fatalf("create error: %v", err)
			}
			if got := activeSpec(t, app).ComputerUse; got != tt.want {
				t.Errorf(
					"ComputerUse = %v, want %v", got, tt.want,
				)
			}
		})
	}
}

func TestCreateComputerUseRejectedOnE2B(t *testing.T) {
	app := testApp(t)
	_, err := run(t, app,
		"create", "sandbox-pod",
		"--provider", "e2b",
		"--computer-use",
	)
	if err == nil {
		t.Fatal("expected error for e2b computer-use")
	}

	var env *output.Error
	if !errors.As(err, &env) {
		t.Fatalf("expected *output.Error envelope, got %T: %v", err, err)
	}
	if env.Code != output.CodeUsage {
		t.Errorf("Code = %q, want %q", env.Code, output.CodeUsage)
	}
	if env.ExitCode != 2 {
		t.Errorf("ExitCode = %d, want 2", env.ExitCode)
	}
	if !strings.Contains(env.Message, "e2b") {
		t.Errorf("Message should echo failing input, got: %q", env.Message)
	}
	if !strings.Contains(env.SuggestedFix, "--terminal") {
		t.Errorf(
			"SuggestedFix should point at terminal mode, got: %q",
			env.SuggestedFix,
		)
	}
}

// Daytona joined the unsupported list when the adapter was ported
// to the sandbox-centric CLI: that CLI has no forward verb, its
// ssh accepts no tunnel flags, and preview-url mints a public URL
// rather than a loopback bind, so a display could never be
// tunnelled back to a viewer.
func TestCreateComputerUseRejectedOnDaytona(t *testing.T) {
	app := testApp(t)
	_, err := run(t, app,
		"create", "sandbox-pod",
		"--provider", "daytona",
		"--computer-use",
	)
	if err == nil {
		t.Fatal("expected error for daytona computer-use")
	}

	var env *output.Error
	if !errors.As(err, &env) {
		t.Fatalf("expected *output.Error envelope, got %T: %v", err, err)
	}
	if env.ExitCode != 2 {
		t.Errorf("ExitCode = %d, want 2", env.ExitCode)
	}
	if !strings.Contains(env.Message, "daytona") {
		t.Errorf("Message should echo failing input, got: %q", env.Message)
	}
}

// Rejection must land before any provisioning, so even a dry
// run refuses the unsupported combination.
func TestCreateComputerUseRejectedOnE2BDryRun(t *testing.T) {
	app := testApp(t)
	_, err := run(t, app,
		"create", "sandbox-pod",
		"--provider", "e2b",
		"--computer-use",
		"--dry-run",
	)
	if err == nil {
		t.Fatal("expected error for e2b computer-use dry run")
	}
}

func TestCreateComputerUseAllowedOnMock(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app,
		"create", "ok-pod",
		"--provider", "mock",
		"--computer-use",
		"--dry-run",
	); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAlias_ls(t *testing.T) {
	app := testApp(t)

	_, err := run(t, app,
		"create", "alias-pod",
		"--provider", "mock",
	)
	if err != nil {
		t.Fatalf("create error: %v", err)
	}

	out, err := run(t, app, "ls")
	if err != nil {
		t.Fatalf("ls alias error: %v", err)
	}
	if !strings.Contains(out, "alias-pod") {
		t.Errorf("expected pod via ls alias, got: %s", out)
	}
}

func TestPsWideFormat(t *testing.T) {
	app := testApp(t)

	_, err := run(t, app,
		"create", "wide-pod",
		"--provider", "mock",
		"--image", "nvidia/cuda:12",
	)
	if err != nil {
		t.Fatalf("create error: %v", err)
	}

	out, err := run(t, app, "ps", "--format", "wide")
	if err != nil {
		t.Fatalf("ps wide error: %v", err)
	}
	if !strings.Contains(out, "IMAGE") {
		t.Errorf("expected IMAGE column in wide, got: %s", out)
	}
	if !strings.Contains(out, "nvidia/cuda:12") {
		t.Errorf("expected image value, got: %s", out)
	}
}

func TestMissingPodError(t *testing.T) {
	app := testApp(t)
	_, err := run(t, app, "show", "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent pod")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected not found error, got: %v", err)
	}
}

func TestUseRequiresArg(t *testing.T) {
	app := testApp(t)
	_, err := run(t, app, "use")
	if err == nil {
		t.Fatal("expected error for missing arg")
	}
}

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
		err := originalRunE(cmd, args)
		captured = cmd.Context()
		return err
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
		err := originalRunE(cmd, args)
		captured = cmd.Context()
		return err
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
