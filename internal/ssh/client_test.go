package ssh

import (
	"context"
	"log"
	"os"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

func newTestClient(
	t *testing.T,
) (*DefaultClient, *FakeRunner) {
	t.Helper()
	runner := NewFakeRunner()
	tmpDir := t.TempDir()
	logger := log.New(os.Stderr, "", 0)

	return &DefaultClient{
		Runner: runner,
		Config: &ConfigManager{
			Path: tmpDir + "/.ssh/config",
		},
		Dots:   &DotfileSyncer{Runner: runner, Files: nil},
		Tmux:   NewTmuxManager(runner),
		Ports:  &PortChecker{CheckFunc: func(int) error { return nil }},
		Logger: logger,
	}, runner
}

func testConn() *domain.SSHConfig {
	return &domain.SSHConfig{
		Host:    "10.0.0.1",
		Port:    22,
		User:    "ubuntu",
		KeyPath: "/tmp/key",
	}
}

func TestDefaultClient_Connect_Basic(t *testing.T) {
	client, runner := newTestClient(t)
	pod := &domain.Pod{ID: "1", Name: "raven"}
	conn := testConn()

	opts := ConnectOptions{
		Port:         22,
		SyncDotfiles: false,
		TmuxSession:  "",
	}

	err := client.Connect(
		context.Background(), pod, conn, opts,
	)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	// should have one Interactive call to ssh
	found := false
	for _, c := range runner.Calls {
		if c.Name == "ssh" {
			found = true
			joined := strings.Join(c.Args, " ")
			if !strings.Contains(
				joined, "ubuntu@10.0.0.1",
			) {
				t.Errorf(
					"missing destination; args: %v",
					c.Args,
				)
			}
		}
	}
	if !found {
		t.Error("no ssh call recorded")
	}
}

func TestDefaultClient_Connect_WithPorts(t *testing.T) {
	client, runner := newTestClient(t)
	pod := &domain.Pod{ID: "1", Name: "raven"}
	conn := testConn()

	opts := ConnectOptions{
		Port:         22,
		SyncDotfiles: false,
		ForwardPorts: []PortMapping{
			{Local: 8888, Remote: 8888},
		},
	}

	err := client.Connect(
		context.Background(), pod, conn, opts,
	)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	for _, c := range runner.Calls {
		if c.Name == "ssh" {
			joined := strings.Join(c.Args, " ")
			if !strings.Contains(
				joined, "-L 8888:localhost:8888",
			) {
				t.Errorf("missing -L flag; args: %v", c.Args)
			}
		}
	}
}

func TestDefaultClient_Connect_WithTmux(t *testing.T) {
	client, runner := newTestClient(t)
	// tmux has-session will fail (no session) -> new-session
	runner.RunErr["ssh"] = nil

	pod := &domain.Pod{ID: "1", Name: "raven"}
	conn := testConn()

	opts := ConnectOptions{
		Port:         22,
		SyncDotfiles: false,
		TmuxSession:  "pod-",
	}

	err := client.Connect(
		context.Background(), pod, conn, opts,
	)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	// last call should be Interactive ssh with tmux args
	lastCall := runner.LastCall()
	joined := strings.Join(lastCall.Args, " ")
	if !strings.Contains(joined, "tmux") {
		t.Errorf(
			"expected tmux in final ssh args; got: %v",
			lastCall.Args,
		)
	}
}

func TestDefaultClient_Connect_PortOverride(t *testing.T) {
	client, runner := newTestClient(t)
	pod := &domain.Pod{ID: "1", Name: "raven"}
	conn := testConn()

	opts := ConnectOptions{
		Port:         2222,
		SyncDotfiles: false,
	}

	err := client.Connect(
		context.Background(), pod, conn, opts,
	)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	for _, c := range runner.Calls {
		if c.Name == "ssh" {
			joined := strings.Join(c.Args, " ")
			if !strings.Contains(joined, "-p 2222") {
				t.Errorf(
					"missing port override; args: %v",
					c.Args,
				)
			}
		}
	}
}

func TestDefaultClient_Connect_IdentityOverride(
	t *testing.T,
) {
	client, runner := newTestClient(t)
	pod := &domain.Pod{ID: "1", Name: "raven"}
	conn := testConn()

	opts := ConnectOptions{
		Port:        22,
		IdentityKey: "/custom/key",
	}

	err := client.Connect(
		context.Background(), pod, conn, opts,
	)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	for _, c := range runner.Calls {
		if c.Name == "ssh" {
			joined := strings.Join(c.Args, " ")
			if !strings.Contains(
				joined, "-i /custom/key",
			) {
				t.Errorf(
					"missing identity override; args: %v",
					c.Args,
				)
			}
		}
	}
}

func TestDefaultClient_Exec_Basic(t *testing.T) {
	client, runner := newTestClient(t)
	runner.RunOutput["ssh"] = []byte("hello world\n")

	pod := &domain.Pod{ID: "1", Name: "raven"}
	conn := testConn()

	out, err := client.Exec(
		context.Background(),
		pod,
		conn,
		[]string{"echo", "hello", "world"},
		DefaultExecOptions(),
	)
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}

	if string(out) != "hello world\n" {
		t.Errorf("output = %q", string(out))
	}
}

func TestDefaultClient_Exec_WithTTY(t *testing.T) {
	client, runner := newTestClient(t)
	pod := &domain.Pod{ID: "1", Name: "raven"}
	conn := testConn()

	opts := ExecOptions{TTY: true, Port: 22}
	_, err := client.Exec(
		context.Background(),
		pod, conn, []string{"htop"}, opts,
	)
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}

	call := runner.LastCall()
	joined := strings.Join(call.Args, " ")
	if !strings.Contains(joined, "-t") {
		t.Errorf("missing -t flag; args: %v", call.Args)
	}
}

func TestDefaultClient_Exec_PortOverride(t *testing.T) {
	client, runner := newTestClient(t)
	pod := &domain.Pod{ID: "1", Name: "raven"}
	conn := testConn()

	opts := ExecOptions{Port: 2222}
	_, _ = client.Exec(
		context.Background(),
		pod, conn, []string{"ls"}, opts,
	)

	call := runner.LastCall()
	joined := strings.Join(call.Args, " ")
	if !strings.Contains(joined, "-p 2222") {
		t.Errorf(
			"missing port override; args: %v", call.Args,
		)
	}
}
