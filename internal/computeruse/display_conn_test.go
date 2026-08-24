package computeruse

import (
	"context"
	"io"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

// connOnly is a transport with no SSH config at all — the shape the
// docker adapter presents. It records the scripts it is asked to run
// so a test can assert the provisioner reached the pod through Exec.
type connOnly struct {
	scripts []string
	stdout  string
	err     error
}

func (c *connOnly) Exec(
	_ context.Context, cmd string,
) (string, string, error) {
	c.scripts = append(c.scripts, cmd)
	return c.stdout, "", c.err
}

func (c *connOnly) Upload(context.Context, string, string) error {
	return nil
}

func (c *connOnly) Download(context.Context, string, string) error {
	return nil
}

func (c *connOnly) Close() error { return nil }

// Forward reports a working forward: docker's does, through socat.
func (c *connOnly) Forward(
	context.Context, int, int,
) (io.Closer, error) {
	return io.NopCloser(strings.NewReader("")), nil
}

// CanForward is true for the same reason: this models docker.
func (c *connOnly) CanForward() bool { return true }

// SSHConfig is nil exactly as the docker connector's is.
func (c *connOnly) SSHConfig() *domain.SSHConfig { return nil }

// TestHealthOverConnectorWithoutSSH pins the docker case: a live
// stack must be readable through Connector.Exec on a pod that has no
// SSH config. Before this, Health dereferenced the nil config and
// the process died with SIGSEGV.
func TestHealthOverConnectorWithoutSSH(t *testing.T) {
	conn := &connOnly{stdout: "1 5901 6080\n"}
	p := NewProvisioner(nil)
	pod := &domain.Pod{Name: "showcase-demo", ID: "abc"}

	stack, ok, err := p.Health(context.Background(), pod, conn)
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if !ok {
		t.Fatal("Health reported no stack; want the live one")
	}
	if stack.Display != 1 {
		t.Errorf("Display = %d; want 1", stack.Display)
	}
	if len(conn.scripts) == 0 {
		t.Error("Health never reached the pod through Exec")
	}
}

// TestTeardownOverConnectorWithoutSSH pins stop/destroy: both share
// this path, and both panicked on a docker pod.
func TestTeardownOverConnectorWithoutSSH(t *testing.T) {
	conn := &connOnly{}
	p := NewProvisioner(nil)
	pod := &domain.Pod{Name: "showcase-demo", ID: "abc"}

	if err := p.Teardown(context.Background(), pod, conn); err != nil {
		t.Fatalf("Teardown: %v", err)
	}
	if len(conn.scripts) == 0 {
		t.Fatal("Teardown never reached the pod through Exec")
	}
}

// TestNilConnectorIsRefusedNotDereferenced keeps the guard honest: a
// genuinely absent transport is an error, never a panic.
func TestNilConnectorIsRefusedNotDereferenced(t *testing.T) {
	p := NewProvisioner(nil)
	pod := &domain.Pod{Name: "showcase-demo", ID: "abc"}

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("nil connector panicked: %v", r)
		}
	}()
	_, err := p.Ensure(context.Background(), pod, nil)
	if err == nil {
		t.Fatal("Ensure(nil) = nil error; want a refusal")
	}
	if !strings.Contains(err.Error(), "transport") {
		t.Errorf("error %q does not name the missing transport", err)
	}
}
