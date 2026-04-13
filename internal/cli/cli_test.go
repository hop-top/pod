package cli_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/pod/internal/adapter/mock"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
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

	out, err := run(t, app, "stop", "lifecycle-pod")
	if err != nil {
		t.Fatalf("stop error: %v", err)
	}
	if !strings.Contains(out, "stopped") {
		t.Errorf("expected stopped message, got: %s", out)
	}

	out, err = run(t, app, "start", "lifecycle-pod")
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
	content := `name: file-pod
provider: mock
image: ubuntu:22.04
gpu:
  type: H100
  count: 2
env:
  CUDA_VISIBLE_DEVICES: "0,1"
`
	if err := os.WriteFile(specFile, []byte(content), 0o644); err != nil {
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
