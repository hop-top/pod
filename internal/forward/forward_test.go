package forward_test

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/forward"
	"hop.top/pod/internal/ssh/sshtest"
)

func testPod() *domain.Pod {
	return &domain.Pod{
		ID:   "pod-1",
		Name: "quiet-raven",
	}
}

func testConn() *domain.SSHConfig {
	return &domain.SSHConfig{
		Host:    "10.0.0.1",
		Port:    22,
		User:    "root",
		KeyPath: "/tmp/key",
	}
}

func TestForward(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	fwd := forward.NewSSHForwarder(runner)

	err := fwd.Forward(
		context.Background(),
		testPod(), testConn(),
		[]forward.PortMapping{
			{Local: 8888, Remote: 8888},
			{Local: 6006, Remote: 6006},
		},
	)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}

	call := runner.LastCall()
	s := call.String()

	if !strings.Contains(s, "-L 127.0.0.1:8888:localhost:8888") {
		t.Errorf("missing loopback -L 8888 in %q", s)
	}
	if !strings.Contains(s, "-L 127.0.0.1:6006:localhost:6006") {
		t.Errorf("missing loopback -L 6006 in %q", s)
	}
	if !strings.Contains(s, "-o ExitOnForwardFailure=yes") {
		t.Errorf("missing ExitOnForwardFailure in %q", s)
	}
	if !strings.Contains(s, "-N") {
		t.Errorf("missing -N in %q", s)
	}
	if !strings.Contains(s, "root@10.0.0.1") {
		t.Errorf("missing dest in %q", s)
	}
}

func TestForward_NoMappings(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	fwd := forward.NewSSHForwarder(runner)

	err := fwd.Forward(
		context.Background(),
		testPod(), testConn(),
		nil,
	)
	if err == nil {
		t.Fatal("expected error for empty mappings")
	}
}

func TestAutoDetect(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	// Simulate ss -tlnp output.
	runner.RunOutput["ssh"] = []byte(
		"State  Recv-Q Send-Q  Local Address:Port\n" +
			"LISTEN 0      128     *:8888  *:*\n" +
			"LISTEN 0      128     *:8741  *:*\n" +
			"LISTEN 0      128     *:22    *:*\n",
	)

	fwd := forward.NewSSHForwarder(runner)

	detected, err := fwd.AutoDetect(
		context.Background(),
		testPod(), testConn(),
	)
	if err != nil {
		t.Fatalf("AutoDetect: %v", err)
	}

	if len(detected) != 2 {
		t.Fatalf("detected = %d; want 2", len(detected))
	}

	services := map[string]int{}
	for _, d := range detected {
		services[d.Service] = d.Port
	}

	if port, ok := services["Jupyter"]; !ok || port != 8888 {
		t.Errorf("missing Jupyter:8888; got %v", services)
	}
	if port, ok := services["vLLM"]; !ok || port != 8741 {
		t.Errorf("missing vLLM:8741; got %v", services)
	}
}

func TestAutoDetect_NoKnownServices(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	runner.RunOutput["ssh"] = []byte(
		"State  Recv-Q Send-Q  Local Address:Port\n" +
			"LISTEN 0      128     *:3000  *:*\n",
	)

	fwd := forward.NewSSHForwarder(runner)

	detected, err := fwd.AutoDetect(
		context.Background(),
		testPod(), testConn(),
	)
	if err != nil {
		t.Fatalf("AutoDetect: %v", err)
	}
	if len(detected) != 0 {
		t.Errorf("expected 0 detected; got %d", len(detected))
	}
}
