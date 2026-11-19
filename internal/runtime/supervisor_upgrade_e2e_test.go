//go:build supervisor_e2e

package runtime_test

import (
	"context"
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hop.top/pod/internal/runtime"
)

//go:embed testdata/harness-pre-0700.Dockerfile
var preHomeModeDockerfile string

// Upgrade path of a pod whose supervisor container was created from
// the image before the home mount points became 0700. Same host
// requirements as TestSupervisorE2E (POD_E2E_SSH, POD_E2E_HSD_SRC,
// optional POD_E2E_PATH). Only pod-sup-test-* objects are created and
// they are removed by exact name.
//
// POD_E2E_STRICT_RECREATE=1 makes a plain Stop/Start that keeps the
// old image a failure instead of an observation.
func TestSupervisorUpgradeE2E(t *testing.T) {
	target, src := os.Getenv("POD_E2E_SSH"), os.Getenv("POD_E2E_HSD_SRC")
	if target == "" || src == "" {
		t.Skip("POD_E2E_SSH and POD_E2E_HSD_SRC not set")
	}
	h := sshHost{target: target, path: os.Getenv("POD_E2E_PATH")}
	if h.path == "" {
		h.path = "/usr/local/bin"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()

	const (
		oldImage  = "pod-sup-test-rollout-old:1"
		newImage  = "pod-sup-test-rollout-new:1"
		volPrefix = "pod-sup-test-rollout-"
	)
	homes := map[string]string{
		"claude":   "/home/pod/.claude",
		"codex":    "/home/pod/.codex",
		"opencode": "/home/pod/.local/share/opencode",
		"pi":       "/home/pod/.pi",
	}
	dir, err := os.MkdirTemp("/tmp", "podsupup")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	svc := runtime.NewSupervisorService(runtime.SupervisorConfig{
		StateDir:     filepath.Join(dir, "state"),
		RegistryPath: filepath.Join(dir, "hop", "registry.json"),
		Note:         func(f string, a ...any) { t.Logf(f, a...) },
	})
	mk := func(image string) runtime.Runtime {
		return runtime.NewDevcontainer(runtime.DevcontainerConfig{
			Image: image, AllowBuild: true, HSDSrc: src, VolumePrefix: volPrefix,
		})
	}
	rtOld, rtNew := mk(oldImage), mk(newImage)

	const fake = "pod-sup-test-FAKE-secret-value-0002"
	secFile := filepath.Join(dir, "fake-secret")
	if err := os.WriteFile(secFile, []byte(fake+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := runtime.SupervisorSpec{Pod: "sup-test-up", Secrets: []runtime.DeclaredSecret{{
		Harness: "claude", Env: "CLAUDE_CODE_OAUTH_TOKEN",
		Source: runtime.SecretSource{Kind: runtime.SourceFile, Ref: secFile},
	}}}
	name := spec.Name()

	sh := func(cmd string) string {
		t.Helper()
		out, stderr, err := h.Exec(ctx, cmd)
		if err != nil {
			t.Fatalf("%s: %v\n%s%s", cmd, err, out, stderr)
		}
		return strings.TrimSpace(out)
	}
	cleanup := func() {
		_, _, _ = h.Exec(ctx, "docker rm -f "+name+" "+name+"-prep")
		_, _, _ = h.Exec(ctx, "docker rm -f pod-sup-test-rollout-seed")
		_, _, _ = h.Exec(ctx, "docker volume rm "+runtime.StateVolumePrefix+name)
		for tool := range homes {
			_, _, _ = h.Exec(ctx, "docker volume rm "+volPrefix+tool)
		}
		_, _, _ = h.Exec(ctx, "docker rmi "+oldImage+" "+newImage)
	}
	cleanup()
	defer cleanup()

	// Old image: the embedded pre-change Dockerfile, built under a test tag.
	sh("printf %s " + runtime.Quote(preHomeModeDockerfile) +
		" | docker build --build-context hsd=" + runtime.Word(src) + " -t " + oldImage + " -")

	// seed rewrites every home the way an old pod left it: content
	// owned by the old harness uid 1000, directories 0755, a nested
	// tree, a private file and a file the harness never owned.
	seed := func() {
		t.Helper()
		var script string
		for _, home := range homes {
			script += "mkdir -p " + home + "/deep/er && " +
				"echo keep > " + home + "/pod-sup-test-marker && " +
				"echo nested > " + home + "/deep/er/file && " +
				"echo private > " + home + "/deep/private && chmod 0600 " + home + "/deep/private && " +
				"chown -R 1000:1000 " + home + " && chmod 0755 " + home + " && "
		}
		cmd := "docker run --rm --name pod-sup-test-rollout-seed --user 0:0 --network none" +
			" --entrypoint sh"
		for tool, home := range homes {
			cmd += " -v " + volPrefix + tool + ":" + home
		}
		sh(cmd + " " + oldImage + " -c " + runtime.Quote(script+"true"))
	}
	stat := func(path string) string {
		return sh("docker exec " + name + " stat -c '%u:%g %a' " + path)
	}
	imageOf := func() string { return sh("docker inspect --format '{{.Image}}' " + name) }
	imageID := func(tag string) string { return sh("docker image inspect --format '{{.Id}}' " + tag) }
	secPath := runtime.SecretPath("claude", "CLAUDE_CODE_OAUTH_TOKEN")
	secretLayout := func() string {
		return sh("docker exec " + name + " stat -c '%a %u:%g %F' /var/lib/hsd/secrets /var/lib/hsd/secrets/claude " + secPath)
	}

	seed()
	if _, err := svc.Start(ctx, rtOld, h, spec); err != nil {
		t.Fatalf("Start (old image): %v", err)
	}
	if imageOf() != imageID(oldImage) {
		t.Fatalf("supervisor not on the old image")
	}
	layout := secretLayout()
	t.Logf("secret layout (old pod): %s", strings.ReplaceAll(layout, "\n", " | "))

	// a running supervisor is left alone by a Start with the new image
	if _, err := svc.Start(ctx, rtNew, h, spec); err != nil {
		t.Fatalf("Start while running: %v", err)
	}
	if sh("docker inspect --format '{{.State.Running}}' "+name) != "true" || imageOf() != imageID(oldImage) {
		t.Errorf("running old supervisor was touched by Start")
	}
	t.Logf("running old supervisor after Start with new image: image unchanged (old)")

	// plain Stop/Start with the new image over homes an old pod left
	if err := svc.Stop(ctx, rtOld, h, spec); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	seed()
	if _, err := svc.Start(ctx, rtNew, h, spec); err != nil {
		t.Fatalf("Start (new image, existing container): %v", err)
	}
	verify := func(label string) {
		t.Helper()
		for _, home := range homes {
			if got := stat(home); got != "1001:1001 700" {
				t.Errorf("%s: home %s = %q, want 1001:1001 700", label, home, got)
			}
			if out := sh("docker exec -u 1001 " + name + " find " + home + " ! -uid 1001"); out != "" {
				t.Errorf("%s: files not owned by 1001 under %s:\n%s", label, home, out)
			}
			if got := sh("docker exec -u 1001 " + name + " cat " + home + "/pod-sup-test-marker " + home + "/deep/er/file " + home + "/deep/private"); got != "keep\nnested\nprivate" {
				t.Errorf("%s: content under %s = %q", label, home, got)
			}
			if got := sh("docker exec -u 1001 " + name + " stat -c %a " + home + "/deep/private"); got != "600" {
				t.Errorf("%s: private file mode = %q, want 600 kept", label, got)
			}
			// the harness user can read and write its home
			sh("docker exec -u 1001 " + name + " sh -c 'echo w > " + home + "/pod-sup-test-write && cat " + home + "/pod-sup-test-write'")
		}
		if got := secretLayout(); got != layout {
			t.Errorf("%s: secret layout changed:\n%s\nwas\n%s", label, got, layout)
		}
		if out := sh("docker exec -u 0:0 " + name + " cat " + secPath); out != fake {
			t.Errorf("%s: secret content changed", label)
		}
	}
	verify("stop/start")

	if imageOf() == imageID(newImage) {
		t.Log("stop/start recreated the supervisor on the new image")
		return
	}
	msg := "plain Stop/Start keeps the supervisor container on the OLD image " +
		"(docker start of the existing container); no pod verb recreates it"
	if os.Getenv("POD_E2E_STRICT_RECREATE") == "1" {
		t.Error(msg)
	} else {
		t.Log("GAP: " + msg)
	}

	// documented operator step: stop, remove the container only (state
	// volume and homes stay), start again.
	if err := svc.Stop(ctx, rtNew, h, spec); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	sh("docker rm " + name)
	seed()
	if _, err := svc.Start(ctx, rtNew, h, spec); err != nil {
		t.Fatalf("Start after container removal: %v", err)
	}
	if imageOf() != imageID(newImage) {
		t.Errorf("after removing the container the supervisor is not on the new image")
	}
	verify("remove container")
	if err := svc.Stop(ctx, rtNew, h, spec); err != nil {
		t.Fatalf("final Stop: %v", err)
	}
}
