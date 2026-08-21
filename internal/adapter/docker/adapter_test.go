package docker

import (
	"context"
	"fmt"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

// fakeRunner records commands and returns canned output.
type fakeRunner struct {
	calls  []string
	stdout string
	stderr string
	err    error
}

func (f *fakeRunner) Run(
	_ context.Context,
	name string,
	args ...string,
) (string, string, error) {
	f.calls = append(
		f.calls,
		name+" "+strings.Join(args, " "),
	)
	return f.stdout, f.stderr, f.err
}

func TestProvider(t *testing.T) {
	a := New()
	if a.Provider() != poddomain.ProviderDocker {
		t.Errorf(
			"Provider = %v; want %v",
			a.Provider(), poddomain.ProviderDocker,
		)
	}
}

func TestValidate_ImageRequired(t *testing.T) {
	spec := poddomain.PodSpec{
		Overrides: map[string]any{},
	}
	err := Validate(&spec)
	if err == nil {
		t.Fatal("expected error for missing docker.image")
	}
	if !strings.Contains(err.Error(), "docker.image") {
		t.Errorf("error = %v; want docker.image", err)
	}
}

func TestValidate_Defaults(t *testing.T) {
	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"docker.image": "nvidia/cuda:12.4",
		},
	}
	if err := Validate(&spec); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if spec.Overrides["docker.gpus"] != "all" {
		t.Errorf(
			"gpus = %v; want all",
			spec.Overrides["docker.gpus"],
		)
	}
	if spec.Overrides["docker.runtime"] != "nvidia" {
		t.Errorf(
			"runtime = %v; want nvidia",
			spec.Overrides["docker.runtime"],
		)
	}
}

func TestValidate_PreservesExisting(t *testing.T) {
	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"docker.image":   "img",
			"docker.gpus":    "0",
			"docker.runtime": "runc",
		},
	}
	if err := Validate(&spec); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if spec.Overrides["docker.gpus"] != "0" {
		t.Errorf("gpus overwritten")
	}
	if spec.Overrides["docker.runtime"] != "runc" {
		t.Errorf("runtime overwritten")
	}
}

func TestCreate_BuildsRunArgs(t *testing.T) {
	r := &fakeRunner{
		stdout: "abc123def456789\n",
	}
	a := New(WithRunner(r))

	spec := poddomain.PodSpec{
		Name: "my-gpu",
		Overrides: map[string]any{
			"docker.image":   "nvidia/cuda:12.4",
			"docker.volumes": []string{"/data:/data"},
			"docker.ports":   []string{"8080:80"},
			"docker.env":     []string{"FOO=bar"},
			"docker.name":    "test-ctr",
		},
		EnvVars: map[string]string{"BAZ": "qux"},
	}

	pod, conn, err := a.Create(
		context.Background(), spec,
	)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.ID != "abc123def456789" {
		t.Errorf(
			"pod.ID = %q; want abc123def456789",
			pod.ID,
		)
	}
	if pod.Status != poddomain.StatusRunning {
		t.Errorf(
			"status = %v; want running",
			pod.Status,
		)
	}
	if pod.Metadata["container"] != "abc123def456789" {
		t.Errorf(
			"metadata.container = %q",
			pod.Metadata["container"],
		)
	}
	if conn == nil {
		t.Fatal("connector is nil")
	}

	// First call is docker info (GPU check), second is
	// docker run.
	if len(r.calls) != 2 {
		t.Fatalf("calls = %d; want 2", len(r.calls))
	}
	cmd := r.calls[1]
	for _, want := range []string{
		"docker run -d",
		"--gpus all",
		"--runtime nvidia",
		"--name test-ctr",
		"-v /data:/data",
		"-p 8080:80",
		"-e FOO=bar",
		"-e BAZ=qux",
		"nvidia/cuda:12.4",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf(
				"cmd missing %q:\n  %s", want, cmd,
			)
		}
	}
}

func TestCreate_ImageRequired(t *testing.T) {
	r := &fakeRunner{}
	a := New(WithRunner(r))

	_, _, err := a.Create(
		context.Background(),
		poddomain.PodSpec{},
	)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "docker.image") {
		t.Errorf("error = %v; want docker.image", err)
	}
}

func TestCreate_Error(t *testing.T) {
	r := &fakeRunner{
		stderr: "no such image",
		err:    fmt.Errorf("exit 1"),
	}
	a := New(WithRunner(r))

	_, _, err := a.Create(
		context.Background(),
		poddomain.PodSpec{
			Overrides: map[string]any{
				"docker.image": "bad:image",
			},
		},
	)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "docker run") {
		t.Errorf("error = %v; want docker run", err)
	}
}

func TestDestroy_CallsDockerRm(t *testing.T) {
	r := &fakeRunner{}
	a := New(WithRunner(r))

	err := a.Destroy(
		context.Background(),
		"abc123",
		poddomain.DestroyOpts{},
	)
	if err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if len(r.calls) != 1 {
		t.Fatalf("calls = %d; want 1", len(r.calls))
	}
	want := "docker rm -f abc123"
	if r.calls[0] != want {
		t.Errorf(
			"cmd = %q; want %q", r.calls[0], want,
		)
	}
}

func TestStart_CallsDockerStart(t *testing.T) {
	r := &fakeRunner{}
	a := New(WithRunner(r))

	conn, err := a.Start(
		context.Background(), "abc123",
	)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if conn == nil {
		t.Fatal("connector is nil")
	}
	want := "docker start abc123"
	if r.calls[0] != want {
		t.Errorf(
			"cmd = %q; want %q", r.calls[0], want,
		)
	}
}

func TestStop_CallsDockerStop(t *testing.T) {
	r := &fakeRunner{}
	a := New(WithRunner(r))

	err := a.Stop(context.Background(), "abc123")
	if err != nil {
		t.Fatal(err)
	}
	want := "docker stop abc123"
	if r.calls[0] != want {
		t.Errorf(
			"cmd = %q; want %q", r.calls[0], want,
		)
	}
}

func TestConnect_ReturnsConnector(t *testing.T) {
	r := &fakeRunner{}
	a := New(WithRunner(r))

	conn, err := a.Connect(
		context.Background(), "abc123",
	)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if conn == nil {
		t.Fatal("connector is nil")
	}
	if conn.SSHConfig() != nil {
		t.Error("SSHConfig should be nil for docker")
	}
}

func TestConnector_Exec(t *testing.T) {
	r := &fakeRunner{stdout: "hello\n"}
	a := New(WithRunner(r))

	conn, _ := a.Connect(
		context.Background(), "abc123",
	)
	out, _, err := conn.Exec(
		context.Background(), "echo hello",
	)
	if err != nil {
		t.Fatal(err)
	}
	if out != "hello\n" {
		t.Errorf("stdout = %q", out)
	}
	want := "docker exec abc123 sh -c echo hello"
	if r.calls[0] != want {
		t.Errorf(
			"cmd = %q; want %q", r.calls[0], want,
		)
	}
}

func TestConnector_Upload(t *testing.T) {
	r := &fakeRunner{}
	a := New(WithRunner(r))
	conn, _ := a.Connect(
		context.Background(), "abc123",
	)

	err := conn.Upload(
		context.Background(), "/tmp/f", "/data/f",
	)
	if err != nil {
		t.Fatal(err)
	}
	want := "docker cp /tmp/f abc123:/data/f"
	if r.calls[0] != want {
		t.Errorf(
			"cmd = %q; want %q", r.calls[0], want,
		)
	}
}

func TestConnector_Download(t *testing.T) {
	r := &fakeRunner{}
	a := New(WithRunner(r))
	conn, _ := a.Connect(
		context.Background(), "abc123",
	)

	err := conn.Download(
		context.Background(), "/data/f", "/tmp/f",
	)
	if err != nil {
		t.Fatal(err)
	}
	want := "docker cp abc123:/data/f /tmp/f"
	if r.calls[0] != want {
		t.Errorf(
			"cmd = %q; want %q", r.calls[0], want,
		)
	}
}

func TestConnector_SSHConfig_Nil(t *testing.T) {
	r := &fakeRunner{}
	a := New(WithRunner(r))
	conn, _ := a.Connect(
		context.Background(), "abc123",
	)
	if conn.SSHConfig() != nil {
		t.Error("SSHConfig should return nil")
	}
}

func TestBuildRunArgs(t *testing.T) {
	spec := poddomain.PodSpec{
		Name: "test",
		Overrides: map[string]any{
			"docker.image":   "img:latest",
			"docker.gpus":    "all",
			"docker.runtime": "nvidia",
			"docker.volumes": []string{"/a:/b"},
			"docker.ports":   []string{"80:80"},
			"docker.env":     []string{"X=1"},
		},
	}
	args := buildRunArgs(spec)
	joined := strings.Join(args, " ")

	for _, want := range []string{
		"run -d",
		"--gpus all",
		"--runtime nvidia",
		"--name test",
		"-v /a:/b",
		"-p 80:80",
		"-e X=1",
		"img:latest",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf(
				"args missing %q:\n  %s",
				want, joined,
			)
		}
	}
}

func TestGPURuntimeCheck_Warns(t *testing.T) {
	r := &fakeRunner{stdout: "runc io.containerd"}
	a := New(WithRunner(r))
	// Should not panic; just logs a warning.
	a.checkGPURuntime(context.Background())
	if len(r.calls) != 1 {
		t.Errorf("calls = %d; want 1", len(r.calls))
	}
	want := "docker info --format {{.Runtimes}}"
	if r.calls[0] != want {
		t.Errorf(
			"cmd = %q; want %q", r.calls[0], want,
		)
	}
}

func TestGPURuntimeCheck_NvidiaPresent(t *testing.T) {
	r := &fakeRunner{
		stdout: "runc io.containerd nvidia",
	}
	a := New(WithRunner(r))
	a.checkGPURuntime(context.Background())
	// No assertion beyond no-panic; nvidia is present.
}

// TestConnectorDeclaresForwarding pins the capability the display
// stack gates on. The docker connector forwards through socat with
// no SSH at all, and an earlier rule that asked for SSHConfig
// instead skipped its display stack silently.
func TestConnectorDeclaresForwarding(t *testing.T) {
	conn, err := New(WithRunner(&fakeRunner{})).
		Connect(context.Background(), "deadbeef")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	if conn.SSHConfig() != nil {
		t.Error("docker connector should report a nil SSHConfig")
	}
	if !poddomain.CanForward(conn) {
		t.Error("CanForward = false; docker forwards via socat")
	}
}
