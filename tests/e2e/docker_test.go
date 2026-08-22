//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	dockeradapter "hop.top/pod/internal/adapter/docker"
	poddomain "hop.top/pod/internal/domain"
)

// The e2e suite otherwise drives ProviderMock, so no real adapter has
// end-to-end coverage: the docker adapter's unit tests inject a fake
// runner that records argv and never executes it. That is the same
// blind spot that let the daytona adapter break completely while its
// suite stayed green, and that let `pod start/stop/destroy` panic on
// every docker computer-use pod.
//
// These tests run the real docker CLI against a real daemon through
// the same domain Service the mock tests use.
//
// SAFETY. The daemon these run against may host unrelated containers.
// Every container created here carries testContainerPrefix in its
// name, every assertion targets an exact name, and teardown removes
// only names this test created. Nothing here prunes, and nothing
// enumerates-then-deletes.

// testContainerPrefix marks every container this file creates.
const testContainerPrefix = "pod-e2e-"

// dockerImage must stay running on its own. The adapter runs
// `docker run -d` and buildRunArgs ends at the image name -- there is
// no override for a container command -- so an image whose default
// CMD exits immediately (alpine's /bin/sh with no TTY) would be gone
// before the first assertion. pod-showcase:trixie defaults to
// `sleep infinity` and is the image this adapter actually targets.
const dockerImage = "pod-showcase:trixie"

// requireDocker skips unless a daemon is actually reachable. A docker
// binary on PATH is not enough: this machine has one and no daemon.
func requireDocker(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker binary not in PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(
		ctx, "docker", "info", "--format", "{{.ServerVersion}}",
	).CombinedOutput(); err != nil {
		t.Skipf("docker daemon not reachable: %v: %s", err, strings.TrimSpace(string(out)))
	}
}

// bootstrapDocker mirrors bootstrap() but wires the real docker
// adapter instead of the mock.
//
// Lifecycle verbs (Start/Stop/Connect) are not on Service -- that is a
// generic CRUD wrapper. The CLI resolves an adapter from the registry
// and calls them on it directly, so these tests do the same.
func bootstrapDocker(t *testing.T) *poddomain.Components {
	t.Helper()
	db := filepath.Join(t.TempDir(), "e2e-docker.db")

	comp, err := poddomain.Bootstrap(db, nil, dockeradapter.New())
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	return comp
}

// uniqueName returns a container name unique to this test run, so
// concurrent or repeated runs never collide on the daemon.
func uniqueName(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("%s%d-%s", testContainerPrefix, os.Getpid(),
		strings.ToLower(strings.ReplaceAll(t.Name(), "/", "-")))
}

// forceRemove deletes exactly one container by name. Safe to call when
// the container never existed.
func forceRemove(t *testing.T, name string) {
	t.Helper()
	if !strings.HasPrefix(name, testContainerPrefix) {
		t.Fatalf("refusing to remove %q: not a test container", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "docker", "rm", "-f", name).Run()
}

// containerState returns the docker-reported state of one container,
// or "" when it does not exist.
//
// Absence must be distinguished from an unreachable daemon: several
// assertions here treat "" as proof the container is gone (after
// Destroy, after a failed Create), so folding every inspect error
// into "" would let a daemon outage mid-test pass those assertions.
// Only the daemon's explicit "no such object" maps to ""; any other
// error fails the test loudly.
func containerState(t *testing.T, name string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(
		ctx, "docker", "inspect", "-f", "{{.State.Status}}", name,
	).CombinedOutput()
	if err != nil {
		if strings.Contains(strings.ToLower(string(out)), "no such object") {
			return ""
		}
		t.Fatalf("docker inspect %s: %v: %s", name, err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out))
}

func dockerSpec(name string) poddomain.PodSpec {
	return poddomain.PodSpec{
		Provider: poddomain.ProviderDocker,
		Name:     name,
		Overrides: map[string]any{
			"docker.image": dockerImage,
			"docker.name":  name,
		},
	}
}

// TestE2EDocker_Lifecycle drives create -> stop -> start -> destroy
// through the domain Service against a real daemon, asserting the
// daemon's own view of state after each verb rather than the argv the
// adapter constructed.
func TestE2EDocker_Lifecycle(t *testing.T) {
	requireDocker(t)
	ctx := context.Background()
	comp := bootstrapDocker(t)

	name := uniqueName(t)
	t.Cleanup(func() { forceRemove(t, name) })
	forceRemove(t, name) // clear any residue from an aborted run

	pod := &poddomain.Pod{Spec: dockerSpec(name)}
	if err := comp.Service.Create(ctx, pod); err != nil {
		t.Fatalf("Service.Create: %v", err)
	}
	if got := containerState(t, name); got != "running" {
		t.Fatalf("after Create, daemon reports state %q, want running", got)
	}

	adapter, err := comp.Registry.Get(poddomain.ProviderDocker)
	if err != nil {
		t.Fatalf("Registry.Get: %v", err)
	}

	if err := adapter.Stop(ctx, pod.ID); err != nil {
		t.Fatalf("adapter.Stop: %v", err)
	}
	if got := containerState(t, name); got != "exited" {
		t.Errorf("after Stop, daemon reports state %q, want exited", got)
	}

	if _, err := adapter.Start(ctx, pod.ID); err != nil {
		t.Fatalf("adapter.Start: %v", err)
	}
	if got := containerState(t, name); got != "running" {
		t.Errorf("after Start, daemon reports state %q, want running", got)
	}

	if err := adapter.Destroy(
		ctx, pod.ID, poddomain.DestroyOpts{},
	); err != nil {
		t.Fatalf("adapter.Destroy: %v", err)
	}
	if got := containerState(t, name); got != "" {
		t.Errorf("after Destroy, container still exists in state %q", got)
	}
}

// TestE2EDocker_ConnectorExec proves the connector actually executes
// in the container. The unit suite asserts only that the adapter built
// a `docker exec` argv; nothing confirmed a command ran or that its
// output came back.
func TestE2EDocker_ConnectorExec(t *testing.T) {
	requireDocker(t)
	ctx := context.Background()
	comp := bootstrapDocker(t)

	name := uniqueName(t)
	t.Cleanup(func() { forceRemove(t, name) })
	forceRemove(t, name)

	pod := &poddomain.Pod{Spec: dockerSpec(name)}
	if err := comp.Service.Create(ctx, pod); err != nil {
		t.Fatalf("Service.Create: %v", err)
	}

	adapter, err := comp.Registry.Get(poddomain.ProviderDocker)
	if err != nil {
		t.Fatalf("Registry.Get: %v", err)
	}
	conn, err := adapter.Connect(ctx, pod.ID)
	if err != nil {
		t.Fatalf("adapter.Connect: %v", err)
	}

	const want = "hello-from-container"
	stdout, stderr, err := conn.Exec(ctx, "echo "+want)
	if err != nil {
		t.Fatalf("Exec: %v (stderr=%q)", err, stderr)
	}
	if !strings.Contains(stdout, want) {
		t.Errorf("Exec stdout = %q, want it to contain %q", stdout, want)
	}
}

// TestE2EDocker_CreateRejectsMissingImage pins the failure path
// against the real CLI. A fake runner returns whatever error the test
// author imagined; this asserts the adapter surfaces a genuine daemon
// rejection.
func TestE2EDocker_CreateRejectsMissingImage(t *testing.T) {
	requireDocker(t)
	ctx := context.Background()
	comp := bootstrapDocker(t)

	name := uniqueName(t)
	t.Cleanup(func() { forceRemove(t, name) })

	spec := dockerSpec(name)
	spec.Overrides["docker.image"] =
		"pod-e2e-nonexistent-image:definitely-not-real"
	pod := &poddomain.Pod{Spec: spec}

	if err := comp.Service.Create(ctx, pod); err == nil {
		t.Fatal("Create succeeded with a nonexistent image, want error")
	}
	if got := containerState(t, name); got != "" {
		t.Errorf("failed Create left a container behind in state %q", got)
	}
}
