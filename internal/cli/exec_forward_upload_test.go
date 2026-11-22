package cli_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
	kitdomain "hop.top/kit/go/runtime/domain"
	"hop.top/pod/internal/domain"
)

func TestCapabilitiesIncludesExecForwardUpload(t *testing.T) {
	stdout, _, err := runS(t, "capabilities", "--format", "json")
	if err != nil {
		t.Fatalf("capabilities: %v", err)
	}
	for _, leaf := range []string{`"pod exec"`, `"pod forward"`, `"pod upload"`} {
		if !strings.Contains(stdout, leaf) {
			t.Errorf("capabilities missing %s", leaf)
		}
	}
}

func TestExecCommandOnMockPod(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "exec-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := run(t, app, "exec", "exec-pod", "--", "echo", "hello"); err != nil {
		t.Fatalf("exec: %v", err)
	}
}

func TestUploadCommandOnMockPod(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "up-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create: %v", err)
	}
	localFile := filepath.Join(t.TempDir(), "cfg.yaml")
	if err := os.WriteFile(localFile, []byte("k: v\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, app, "upload", "up-pod", localFile, "/tmp/cfg.yaml"); err != nil {
		t.Fatalf("upload: %v", err)
	}
	_, err := run(t, app, "upload", "up-pod", filepath.Join(t.TempDir(), "missing"), "/tmp/cfg.yaml")
	env := envelope(t, err)
	if env.Code != output.CodeNotFound || env.ExitCode != 3 {
		t.Fatalf("missing file: got %+v, want NOT_FOUND/3", env)
	}
}

func TestForwardCommandValidationAndCapabilityGate(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "fwd-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create: %v", err)
	}
	// Bad port spec -> usage error exit 2.
	_, err := run(t, app, "forward", "fwd-pod", "not-a-mapping")
	env := envelope(t, err)
	if env.Code != output.CodeUsage || env.ExitCode != 2 {
		t.Fatalf("bad mapping: got %+v, want USAGE/2", env)
	}
	// Mock connector does not implement PortForwarder -> refused cleanly.
	_, err = run(t, app, "forward", "fwd-pod", "18080:8080")
	env = envelope(t, err)
	if !strings.Contains(env.Message, "does not support port forwarding") {
		t.Fatalf("unexpected forward refusal: %+v", env)
	}
}

func TestStartRefusesDestroyedPod(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "dead-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := run(t, app, "destroy", "dead-pod", "--force", "--note", "cleanup"); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	_, err := run(t, app, "start", "dead-pod")
	if err == nil || !strings.Contains(err.Error(), "destroyed") {
		t.Fatalf("expected error starting destroyed pod, got: %v", err)
	}
	pods, err := app.Comp.Repo.List(context.Background(), kitdomain.Query{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(pods) != 1 || pods[0].Status != domain.StatusDestroyed {
		t.Fatalf("destroyed pod status mutated: %+v", pods)
	}
}
