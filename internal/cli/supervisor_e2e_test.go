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

	manual, lifecycle, rollout := "sup-test-man", "sup-test-lc", "sup-test-ro"
	names := []string{
		runtime.SupervisorSpec{Pod: manual}.Name(),
		runtime.SupervisorSpec{Pod: lifecycle}.Name(),
		runtime.SupervisorSpec{Pod: rollout}.Name(),
	}
	// A distinct image id with the same content: the "new" image of a roll.
	const newImage = "pod-sup-test-cli-new:1"
	cleanup := func() {
		for _, n := range names {
			_, _, _ = h.Exec(ctx, "docker rm -f "+n+" "+n+"-prep")
			_, _, _ = h.Exec(ctx, "docker volume rm "+runtime.StateVolumePrefix+n)
		}
		for _, tool := range []string{"claude", "codex", "opencode", "pi"} {
			_, _, _ = h.Exec(ctx, "docker volume rm "+volPrefix+tool)
		}
		_, _, _ = h.Exec(ctx, "docker rmi "+newImage)
	}
	cleanup()
	defer cleanup()
	if _, se, err := h.ExecStdin(ctx, "docker build -t "+newImage+" -",
		strings.NewReader("FROM "+image+"\nLABEL pod.test.roll=new\n")); err != nil {
		t.Fatalf("build %s: %v %s", newImage, err, se)
	}
	sh := func(cmd string) string {
		t.Helper()
		o, se, err := h.Exec(ctx, cmd)
		if err != nil {
			t.Fatalf("%s: %v %s", cmd, err, se)
		}
		return strings.TrimSpace(o)
	}
	imageID := func(tag string) string { return sh("docker image inspect --format '{{.Id}}' " + tag) }
	runsImage := func(container string) string { return sh("docker inspect --format '{{.Image}}' " + container) }
	containerID := func(container string) string { return sh("docker inspect --format '{{.Id}}' " + container) }
	isRunning := func(container string) bool {
		return sh("docker inspect --format '{{.State.Running}}' "+container) == "true"
	}
	const olderNote = "older image"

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

	// --- roll a new image: reuse by default, explicit --recreate ---
	const fakeSecret = "pod-sup-test-FAKE-secret-value-0003"
	secFile := filepath.Join(dir, "fake-secret")
	if err := os.WriteFile(secFile, []byte(fakeSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.mustRun(t, "create", rollout, "--provider", "mock")
	if err := e.app.Secrets.Put(rollout, runtime.DeclaredSecret{
		Harness: "claude", Env: "CLAUDE_CODE_OAUTH_TOKEN",
		Source: runtime.SecretSource{Kind: runtime.SourceFile, Ref: secFile},
	}); err != nil {
		t.Fatal(err)
	}
	ro := names[2]
	secPath := runtime.SecretPath("claude", "CLAUDE_CODE_OAUTH_TOKEN")
	secLayout := func() string {
		return sh("docker exec " + ro + " stat -c '%a %u:%g %F' /var/lib/hsd/secrets /var/lib/hsd/secrets/claude " + secPath)
	}
	if _, errOut, err := runWrapped(t, e.app, "supervisor", "up", rollout); err != nil {
		t.Fatalf("up (old image): %v %s", err, errOut)
	}
	oldID := imageID(image)
	if runsImage(ro) != oldID {
		t.Fatalf("rollout supervisor not on %s", image)
	}
	layout := secLayout()
	// Docker re-applies the image's mount point mode to a volume that is
	// still empty, so each home gets content, as a used pod's would.
	homes := []string{"/home/pod/.claude", "/home/pod/.codex", "/home/pod/.local/share/opencode", "/home/pod/.pi"}
	for _, home := range homes {
		sh("docker exec -u 1001 " + ro + " sh -c 'echo keep > " + home + "/pod-sup-test-marker'")
	}
	configured = newImage

	// running + new image configured: plain up reuses it and notes the drift
	_, errOut, err := runWrapped(t, e.app, "supervisor", "up", rollout)
	if err != nil || !strings.Contains(errOut, olderNote) {
		t.Errorf("up on a running outdated supervisor: err %v, note missing:\n%s", err, errOut)
	}
	// --recreate while running: refused, nothing touched
	runID := containerID(ro)
	_, errOut, err = runWrapped(t, e.app, "supervisor", "up", rollout, "--recreate=true")
	if err == nil || exitCode(err) != 4 {
		t.Errorf("--recreate while running: err %v exit %d, want conflict (4)\n%s", err, exitCode(err), errOut)
	}
	if !isRunning(ro) || containerID(ro) != runID || runsImage(ro) != oldID {
		t.Error("a refused --recreate touched the running supervisor")
	}
	if st := status(rollout); st["outdated"] != true || st["running"] != true {
		t.Errorf("status while outdated: %v", st)
	}
	if _, _, err := runWrapped(t, e.app, "supervisor", "down", rollout, "--confirm=yes"); err != nil {
		t.Fatalf("down: %v", err)
	}

	// stopped + plain up: the old container is reused, old image, note
	_, errOut, err = runWrapped(t, e.app, "supervisor", "up", rollout, "--recreate=false")
	if err != nil || !strings.Contains(errOut, olderNote) {
		t.Errorf("plain up on a stopped outdated supervisor: err %v, note missing:\n%s", err, errOut)
	}
	if runsImage(ro) != oldID || containerID(ro) != runID {
		t.Error("plain up replaced the container or its image")
	}
	if _, _, err := runWrapped(t, e.app, "supervisor", "down", rollout, "--confirm=yes"); err != nil {
		t.Fatalf("down: %v", err)
	}

	// dry-run: plan names container, both ids and the kept volumes; touches nothing
	out, errOut, err = runWrapped(t, e.app, "supervisor", "up", rollout, "--recreate=true", "--dry-run", "--format", "json")
	if err != nil {
		t.Fatalf("dry-run: %v %s", err, errOut)
	}
	for _, w := range []string{names[2], oldID, imageID(newImage), "volumes kept"} {
		if !strings.Contains(out, w) {
			t.Errorf("dry-run plan lacks %q:\n%s", w, out)
		}
	}
	if containerID(ro) != runID || isRunning(ro) {
		t.Error("dry-run changed the supervisor")
	}

	// explicit roll
	if _, errOut, err = runWrapped(t, e.app, "supervisor", "up", rollout, "--recreate=true", "--dry-run=false"); err != nil {
		t.Fatalf("up --recreate: %v %s", err, errOut)
	}
	if strings.Contains(errOut, olderNote) {
		t.Errorf("note after the roll: %s", errOut)
	}
	if runsImage(ro) != imageID(newImage) || containerID(ro) == runID {
		t.Error("--recreate did not create the container on the new image")
	}
	if st := status(rollout); st["outdated"] != false || st["running"] != true || st["registry"] != true {
		t.Errorf("status after the roll: %v", st)
	}
	for _, home := range homes {
		if got := sh("docker exec " + ro + " stat -c '%u:%g %a' " + home); got != "1001:1001 700" {
			t.Errorf("home %s = %q, want 1001:1001 700", home, got)
		}
		if got := sh("docker exec -u 1001 " + ro + " cat " + home + "/pod-sup-test-marker"); got != "keep" {
			t.Errorf("home content lost under %s: %q", home, got)
		}
	}
	if got := secLayout(); got != layout {
		t.Errorf("secret layout changed:\n%s\nwas\n%s", got, layout)
	}
	if got := sh("docker exec -u 0:0 " + ro + " cat " + secPath); got != fakeSecret {
		t.Error("secret content changed")
	}
	// --recreate=false is the default again
	if _, _, err := runWrapped(t, e.app, "supervisor", "down", rollout, "--confirm=yes"); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, _, err = runWrapped(t, e.app, "supervisor", "up", rollout, "--recreate=false"); err != nil {
		t.Fatalf("up: %v", err)
	}
	if _, _, err := runWrapped(t, e.app, "supervisor", "down", rollout, "--confirm=yes"); err != nil {
		t.Fatalf("down: %v", err)
	}
	configured = image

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
	// start --recreate rolls the supervisor of an opted-in pod
	configured = newImage
	lc := names[1]
	lcID := containerID(lc)
	e.mustRun(t, "stop", lifecycle)
	_, errOut, err = runWrapped(t, e.app, "start", lifecycle, "--recreate=false")
	if err != nil || !strings.Contains(errOut, olderNote) {
		t.Errorf("start on an outdated supervisor: err %v, note missing:\n%s", err, errOut)
	}
	if containerID(lc) != lcID {
		t.Error("plain start replaced the container")
	}
	// pod running, supervisor running: --recreate is refused
	_, errOut, err = runWrapped(t, e.app, "start", lifecycle, "--recreate=true")
	if err == nil || exitCode(err) != 4 {
		t.Errorf("start --recreate while the supervisor runs: err %v exit %d\n%s", err, exitCode(err), errOut)
	}
	if containerID(lc) != lcID || !isRunning(lc) {
		t.Error("a refused start --recreate touched the supervisor")
	}
	e.mustRun(t, "stop", lifecycle)
	if _, errOut, err = runWrapped(t, e.app, "start", lifecycle, "--recreate=true"); err != nil {
		t.Fatalf("start --recreate: %v %s", err, errOut)
	}
	if runsImage(lc) != imageID(newImage) || containerID(lc) == lcID {
		t.Error("start --recreate did not roll the supervisor to the new image")
	}
	configured = image
	if _, _, err := runWrapped(t, e.app, "start", lifecycle, "--recreate=false"); err != nil {
		t.Fatal(err)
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
