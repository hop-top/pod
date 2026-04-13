package ssh

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

// exitErr1 simulates tmux has-session "not found" (exit 1).
var exitErr1 = &fakeExitError{code: 1}

func testTmuxCfg() *domain.SSHConfig {
	return &domain.SSHConfig{
		Host: "10.0.0.1", Port: 22,
		User: "ubuntu", KeyPath: "/tmp/key",
	}
}

func TestTmuxManager_SessionName(t *testing.T) {
	mgr := NewTmuxManager(NewFakeRunner())
	pod := &domain.Pod{Name: "quiet-raven"}

	got := mgr.SessionName(pod)
	want := "pod-quiet-raven"
	if got != want {
		t.Errorf("SessionName = %q; want %q", got, want)
	}
}

func TestTmuxManager_HasSession_True(t *testing.T) {
	runner := NewFakeRunner()
	mgr := NewTmuxManager(runner)

	exists, err := mgr.HasSession(
		context.Background(),
		testTmuxCfg(),
		"pod-test",
	)
	if err != nil {
		t.Fatalf("HasSession: %v", err)
	}
	if !exists {
		t.Error("expected true (no error = session exists)")
	}
}

func TestTmuxManager_HasSession_False(t *testing.T) {
	runner := NewFakeRunner()
	runner.RunErr["ssh"] = exitErr1
	mgr := NewTmuxManager(runner)

	exists, err := mgr.HasSession(
		context.Background(),
		testTmuxCfg(),
		"pod-test",
	)
	if err != nil {
		t.Fatalf("HasSession: %v", err)
	}
	if exists {
		t.Error("expected false (error = no session)")
	}
}

func TestTmuxManager_HasSession_OtherError(t *testing.T) {
	runner := NewFakeRunner()
	runner.RunErr["ssh"] = errors.New("connection refused")
	mgr := NewTmuxManager(runner)

	_, err := mgr.HasSession(
		context.Background(),
		testTmuxCfg(),
		"pod-test",
	)
	if err == nil {
		t.Fatal("expected error for non-exit-1 failure")
	}
}

func TestTmuxManager_AttachOrCreate_NewSession(
	t *testing.T,
) {
	runner := NewFakeRunner()
	// has-session fails = no existing session
	runner.RunErr["ssh"] = exitErr1
	mgr := NewTmuxManager(runner)

	extra, err := mgr.AttachOrCreate(
		context.Background(),
		testTmuxCfg(),
		"pod-test",
	)
	if err != nil {
		t.Fatalf("AttachOrCreate: %v", err)
	}

	joined := strings.Join(extra, " ")
	if !strings.Contains(joined, "new-session") {
		t.Errorf("expected new-session; got: %v", extra)
	}
}

func TestTmuxManager_AttachOrCreate_ExistingSession(
	t *testing.T,
) {
	runner := NewFakeRunner()
	// has-session succeeds = session exists
	mgr := NewTmuxManager(runner)

	extra, err := mgr.AttachOrCreate(
		context.Background(),
		testTmuxCfg(),
		"pod-test",
	)
	if err != nil {
		t.Fatalf("AttachOrCreate: %v", err)
	}

	joined := strings.Join(extra, " ")
	if !strings.Contains(joined, "attach-session") {
		t.Errorf(
			"expected attach-session; got: %v", extra,
		)
	}
}

func TestTmuxManager_Kill_NoSession(t *testing.T) {
	runner := NewFakeRunner()
	runner.RunErr["ssh"] = exitErr1
	mgr := NewTmuxManager(runner)

	err := mgr.Kill(
		context.Background(),
		testTmuxCfg(),
		"pod-test",
	)
	if err != nil {
		t.Fatalf("Kill (no session): %v", err)
	}
}

func TestTmuxManager_Kill_ExistingSession(t *testing.T) {
	runner := NewFakeRunner()
	mgr := NewTmuxManager(runner)

	err := mgr.Kill(
		context.Background(),
		testTmuxCfg(),
		"pod-test",
	)
	if err != nil {
		t.Fatalf("Kill: %v", err)
	}

	// should have 2 ssh calls: has-session + kill-session
	sshCalls := 0
	for _, c := range runner.Calls {
		if c.Name == "ssh" {
			sshCalls++
		}
	}
	if sshCalls != 2 {
		t.Errorf("ssh calls = %d; want 2", sshCalls)
	}
}
