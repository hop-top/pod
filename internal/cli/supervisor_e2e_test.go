//go:build supervisor_e2e

package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/svcreg"
)

// End-to-end of the supervisor verbs and the opt-in lifecycle against a
// real Docker host reached over SSH. Not part of the normal suite:
//
//	POD_E2E_SSH=user@host POD_E2E_HSD_SRC=/abs/hsd/checkout/on/host \
//	POD_E2E_POD_BIN=/abs/built/pod \
//	  go test -tags supervisor_e2e -run TestSupervisorCLIE2E -v ./internal/cli/
//
// POD_E2E_POD_BIN is a built pod binary: the detached bridge helper
// re-executes it (`pod supervisor bridge`). Optional: POD_E2E_PATH
// (prepended to the remote PATH), POD_E2E_IMAGE (default
// pod-sup-test-harness:2, must exist on the host and carry hsd ready), POD_E2E_IMAGE_OTHER
// (a second existing image, to observe drift; default
// pod-sup-test-harness:1). Only pod-sup-test-* objects are created and
// they are removed by exact name.

type e2eHost struct{ target, path string }

func (h e2eHost) Exec(ctx context.Context, cmd string) (string, string, error) {
	var out, errb bytes.Buffer
	c := exec.CommandContext(ctx, "ssh", "-o", "BatchMode=yes", h.target,
		"export PATH="+h.path+":$PATH; "+cmd)
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	return out.String(), errb.String(), err
}

func (h e2eHost) ExecStdin(ctx context.Context, cmd string, stdin io.Reader) (string, string, error) {
	var out, errb bytes.Buffer
	c := exec.CommandContext(ctx, "ssh", "-T", "-o", "BatchMode=yes", h.target,
		"export PATH="+h.path+":$PATH; "+cmd)
	c.Stdin, c.Stdout, c.Stderr = stdin, &out, &errb
	err := c.Run()
	return out.String(), errb.String(), err
}

func (h e2eHost) Upload(context.Context, string, string) error { return fmt.Errorf("unused") }

func (h e2eHost) Download(ctx context.Context, remote, local string) error {
	return exec.CommandContext(ctx, "scp", "-o", "BatchMode=yes",
		h.target+":"+remote, local).Run()
}

func (h e2eHost) Forward(context.Context, int, int) (io.Closer, error) {
	return nil, fmt.Errorf("unused")
}

func (h e2eHost) SSHConfig() *domain.SSHConfig {
	user, host, _ := strings.Cut(h.target, "@")
	return &domain.SSHConfig{User: user, Host: host, Port: 22}
}

func TestSupervisorCLIE2E(t *testing.T) {
	target, src, bin := os.Getenv("POD_E2E_SSH"), os.Getenv("POD_E2E_HSD_SRC"), os.Getenv("POD_E2E_POD_BIN")
	if target == "" || src == "" || bin == "" {
		t.Skip("POD_E2E_SSH, POD_E2E_HSD_SRC and POD_E2E_POD_BIN not set")
	}
	image := os.Getenv("POD_E2E_IMAGE")
	if image == "" {
		image = "pod-sup-test-harness:2"
	}
	other := os.Getenv("POD_E2E_IMAGE_OTHER")
	if other == "" {
		other = "pod-sup-test-harness:1"
	}
	h := e2eHost{target: target, path: os.Getenv("POD_E2E_PATH")}
	if h.path == "" {
		h.path = "/usr/local/bin"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	dir, err := os.MkdirTemp("/tmp", "podsupclie2e")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("HOME", dir)
	regPath := filepath.Join(dir, "hop", "registry.json")
	stateDir := filepath.Join(dir, "state")
	svc := runtime.NewSupervisorService(runtime.SupervisorConfig{
		StateDir: stateDir, RegistryPath: regPath,
		Bridge: runtime.SSHBridge{Exe: bin},
		Note:   func(f string, a ...any) { t.Logf(f, a...) },
	})

	// Test-only home volumes: the operator's real pod-harness-* volumes
	// are never mounted, chowned or removed here.
	const volPrefix = "pod-sup-test-harness-"
	configured := image
	e := newSupCLI(t)
	e.app.Supervisor = svc
	e.app.SecretHost = func(_ context.Context, pod, rt string) (runtime.Runtime, domain.Connector, runtime.SupervisorSpec, error) {
		r := runtime.NewDevcontainer(runtime.DevcontainerConfig{
			Image: configured, AllowBuild: false, HSDSrc: src, VolumePrefix: volPrefix,
		})
		if rt != runtime.DevcontainerName {
			t.Fatalf("unexpected runtime %q", rt)
		}
		return r, h, runtime.SupervisorSpec{Pod: pod}, nil
	}

	manual, lifecycle := "sup-test-man", "sup-test-lc"
	names := []string{
		runtime.SupervisorSpec{Pod: manual}.Name(),
		runtime.SupervisorSpec{Pod: lifecycle}.Name(),
	}
	cleanup := func() {
		for _, n := range names {
			_, _, _ = h.Exec(ctx, "docker rm -f "+n+" "+n+"-prep")
			_, _, _ = h.Exec(ctx, "docker volume rm "+runtime.StateVolumePrefix+n)
		}
		for _, tool := range []string{"claude", "codex", "opencode", "pi"} {
			_, _, _ = h.Exec(ctx, "docker volume rm "+volPrefix+tool)
		}
	}
	cleanup()
	defer cleanup()

	status := func(pod string) map[string]any {
		t.Helper()
		out := e.mustRun(t, "supervisor", "status", pod, "--format", "json")
		var doc map[string]any
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return doc
	}
	regHas := func(pod string) bool {
		_, ok := mustE2EReg(t, regPath).Get("hsd", pod+"/devcontainer")
		return ok
	}

	// --- manual: up -> status -> down --confirm=yes -> status ---
	e.mustRun(t, "create", manual, "--provider", "mock")
	st := status(manual)
	if st["exists"] != false || st["running"] != false || st["registry"] != false {
		t.Fatalf("before up: %v", st)
	}
	out := e.mustRun(t, "supervisor", "up", manual, "--dry-run")
	if regHas(manual) {
		t.Fatal("dry-run published an entry")
	}
	if o, _, _ := h.Exec(ctx, "docker inspect --format '{{.State.Running}}' "+names[0]); strings.TrimSpace(o) == "true" {
		t.Fatalf("dry-run started the container\n%s", out)
	}
	// cobra keeps flag values between in-process runs: reset --dry-run
	out = e.mustRun(t, "supervisor", "up", manual, "--dry-run=false", "--format", "json")
	t.Logf("up: %s", out)
	st = status(manual)
	if st["running"] != true || st["exists"] != true || st["registry"] != true ||
		st["outdated"] != false || st["endpoint"] == "" || st["endpoint"] == nil {
		t.Fatalf("after up: %v", st)
	}
	if fi, err := os.Stat(st["endpoint"].(string)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("endpoint socket: %v %v", err, fi)
	}
	// repeating up on a running supervisor is safe
	e.mustRun(t, "supervisor", "up", manual)
	// image drift: the configured image now resolves to another id
	configured = other
	st = status(manual)
	if st["outdated"] != true {
		t.Errorf("drift not reported: %v", st)
	}
	configured = image

	if _, _, err := runWrapped(t, e.app, "supervisor", "down", manual); err == nil {
		t.Error("down ran without confirmation")
	}
	if st = status(manual); st["running"] != true {
		t.Errorf("an unconfirmed down stopped it: %v", st)
	}
	if o, se, err := runWrapped(t, e.app, "supervisor", "down", manual, "--confirm=yes"); err != nil {
		t.Fatalf("down: %v\n%s%s", err, o, se)
	}
	st = status(manual)
	if st["running"] != false || st["registry"] != false || st["exists"] != true {
		t.Errorf("after down: %v", st)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "supervisor", names[0])); err == nil {
		t.Error("local supervisor state survived down")
	}

	// --- lifecycle: --supervisor rides start / stop / destroy ---
	e.mustRun(t, "create", lifecycle, "--provider", "mock", "--supervisor")
	e.mustRun(t, "stop", lifecycle) // nothing to bring down yet: tolerated
	e.mustRun(t, "start", lifecycle)
	st = status(lifecycle)
	if st["running"] != true || st["registry"] != true {
		t.Fatalf("start did not bring the supervisor up: %v", st)
	}
	out = e.mustRun(t, "show", lifecycle, "--format", "json")
	if !strings.Contains(out, `"running": true`) || !strings.Contains(out, `"enabled": true`) {
		t.Errorf("show: %s", out)
	}
	e.mustRun(t, "stop", lifecycle)
	st = status(lifecycle)
	if st["running"] != false || st["registry"] != false {
		t.Errorf("stop did not bring the supervisor down: %v", st)
	}
	e.mustRun(t, "start", lifecycle)
	if !regHas(lifecycle) {
		t.Fatal("restart did not publish")
	}
	e.mustRun(t, "destroy", lifecycle, "--force")
	if regHas(lifecycle) {
		t.Error("destroy left a dangling registry entry")
	}
	if _, err := os.Stat(filepath.Join(stateDir, "supervisor", names[1])); err == nil {
		t.Error("destroy left the local supervisor state")
	}
	if o, _, _ := h.Exec(ctx, "docker inspect --format '{{.State.Running}}' "+names[1]); strings.TrimSpace(o) == "true" {
		t.Error("destroy left the supervisor running")
	}
}

func mustE2EReg(t *testing.T, path string) *svcreg.Registry {
	t.Helper()
	r, err := svcreg.NewStore(path).Read()
	if err != nil {
		t.Fatal(err)
	}
	return r
}
