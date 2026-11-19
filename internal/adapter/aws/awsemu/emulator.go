package awsemu

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

//go:embed Dockerfile
var dockerfile []byte

const readyTimeout = 90 * time.Second

// Emulator is a running emulator plus the way to reach it with the
// aws CLI.
type Emulator struct {
	mode      string   // "native" | "docker"
	container string   // docker mode
	env       []string // aws CLI environment
	dir       string   // native mode: scratch HOME
}

// Mode reports the backend in use.
func (e *Emulator) Mode() string { return e.mode }

// Env returns the aws CLI environment (KEY=VALUE).
func (e *Emulator) Env() []string { return append([]string(nil), e.env...) }

// Run executes a command against the emulator. Only "aws" is
// supported. It satisfies the aws adapter's runner interface.
func (e *Emulator) Run(
	ctx context.Context, name string, args ...string,
) (string, string, error) {
	if name != "aws" {
		return "", "", fmt.Errorf("awsemu: only aws is supported, got %q", name)
	}
	var cmd *exec.Cmd
	switch e.mode {
	case "docker":
		a := []string{"exec"}
		for _, kv := range e.env {
			a = append(a, "-e", kv)
		}
		a = append(a, e.container, "aws")
		cmd = exec.CommandContext(ctx, "docker", append(a, args...)...)
	default:
		cmd = exec.CommandContext(ctx, "aws", args...)
		cmd.Env = e.env
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

// AWS runs `aws args...` and returns trimmed stdout.
func (e *Emulator) AWS(ctx context.Context, args ...string) (string, error) {
	out, stderr, err := e.Run(ctx, "aws", args...)
	if err != nil {
		return "", fmt.Errorf("aws %s: %w\n%s", strings.Join(args, " "), err, stderr)
	}
	return strings.TrimSpace(out), nil
}

// Start brings up an emulator for the test, or skips it when neither
// a native install nor a Docker daemon is usable. Teardown is
// registered with t.Cleanup.
func Start(t testing.TB) *Emulator {
	t.Helper()
	mode := os.Getenv("AWSEMU_MODE")
	if mode == "" {
		switch {
		case have("aws-emulator") && have("aws"):
			mode = "native"
		case dockerUsable():
			mode = "docker"
		default:
			t.Skip("aws-emulator: no native install (aws-emulator + aws) and no usable docker daemon")
		}
	}
	var e *Emulator
	var err error
	switch mode {
	case "native":
		e, err = startNative(t)
	case "docker":
		e, err = startDocker(t)
	default:
		t.Fatalf("AWSEMU_MODE=%q; want native or docker", mode)
	}
	if err != nil {
		t.Fatalf("awsemu %s: %v", mode, err)
	}
	return e
}

func have(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}

func dockerUsable() bool {
	if !have("docker") {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "docker", "info", "--format", "{{.ServerVersion}}").Run() == nil
}

func (e *Emulator) waitReady(ctx context.Context) error {
	deadline := time.Now().Add(readyTimeout)
	var last string
	for time.Now().Before(deadline) {
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		_, stderr, err := e.Run(cctx, "aws", "sts", "get-caller-identity")
		cancel()
		if err == nil {
			return nil
		}
		last = strings.TrimSpace(stderr)
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("not ready after %s: %s", readyTimeout, last)
}

func startNative(t testing.TB) (*Emulator, error) {
	home := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()

	cmd := exec.Command("aws-emulator", ServerArgs(port)...)
	cmd.Env = append(Scrub(os.Environ(), []string{"PATH"}), ServerEnv(home)...)
	var logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-done
	})

	env := append(
		ClientEnv(os.Environ(), []string{"PATH"},
			fmt.Sprintf("https://127.0.0.1:%d", port), FilesFor(home, port)),
		"HOME="+home,
	)
	e := &Emulator{mode: "native", env: env, dir: home}
	if err := e.waitReady(context.Background()); err != nil {
		return nil, fmt.Errorf("%w\nemulator log:\n%s", err, logs.String())
	}
	return e, nil
}

func startDocker(t testing.TB) (*Emulator, error) {
	if err := ensureImage(); err != nil {
		return nil, err
	}
	name := fmt.Sprintf("%s-%d-%d", NamePrefix, os.Getpid(), time.Now().UnixNano()%1e6)
	// No port published and no network: the CLI runs inside the
	// container through docker exec.
	out, err := exec.Command("docker", "run", "-d",
		"--name", name, "--network", "none",
		"--label", NamePrefix+"=1",
		ImageTag).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("docker run: %w\n%s", err, out)
	}
	t.Cleanup(func() { removeContainer(name) })

	files := FilesFor("/home/emulator", ContainerPort)
	e := &Emulator{
		mode:      "docker",
		container: name,
		env: ClientEnv(nil, nil,
			fmt.Sprintf("https://127.0.0.1:%d", ContainerPort), files),
	}
	if err := e.waitReady(context.Background()); err != nil {
		logs, _ := exec.Command("docker", "logs", name).CombinedOutput()
		return nil, fmt.Errorf("%w\ncontainer log:\n%s", err, logs)
	}
	return e, nil
}

// removeContainer force-removes one container by exact name. Names
// outside the harness prefix are refused.
func removeContainer(name string) {
	if !strings.HasPrefix(name, NamePrefix+"-") {
		return
	}
	_ = exec.Command("docker", "rm", "-f", name).Run()
}

// daemonArch maps the daemon's architecture to the rpm suffix.
func daemonArch() (string, error) {
	out, err := exec.Command("docker", "info", "--format", "{{.Architecture}}").Output()
	if err != nil {
		return "", err
	}
	switch a := strings.TrimSpace(string(out)); a {
	case "aarch64", "arm64":
		return "aarch64", nil
	case "x86_64", "amd64":
		return "x86_64", nil
	default:
		return "", fmt.Errorf("unsupported docker architecture %q (host %s)", a, runtime.GOARCH)
	}
}

// ensureImage builds the pinned image when it is absent.
func ensureImage() error {
	if exec.Command("docker", "image", "inspect", ImageTag).Run() == nil {
		return nil
	}
	arch, err := daemonArch()
	if err != nil {
		return err
	}
	cmd := exec.Command("docker", "build", "-q", "-t", ImageTag,
		"--build-arg", "EMULATOR_VERSION="+Version,
		"--build-arg", "ARCH="+arch, "-")
	cmd.Stdin = bytes.NewReader(dockerfile)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("docker build: %w\n%s", err, out)
	}
	return nil
}
