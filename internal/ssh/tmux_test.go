package ssh

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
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

func TestTmuxManager_AttachReadOnly_ExistingSession(
	t *testing.T,
) {
	runner := NewFakeRunner()
	// has-session succeeds = session exists
	mgr := NewTmuxManager(runner)

	extra, err := mgr.AttachReadOnly(
		context.Background(),
		testTmuxCfg(),
		"pod-test",
	)
	if err != nil {
		t.Fatalf("AttachReadOnly: %v", err)
	}

	joined := strings.Join(extra, " ")
	for _, want := range []string{
		"attach-session", "-r", "-t pod-test",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf(
				"expected %q in args; got: %v", want, extra,
			)
		}
	}
	if strings.Contains(joined, "new-session") {
		t.Errorf("must not create a session; got: %v", extra)
	}
}

func TestTmuxManager_AttachReadOnly_MissingSession(
	t *testing.T,
) {
	runner := NewFakeRunner()
	// has-session fails = no existing session
	runner.RunErr["ssh"] = exitErr1
	mgr := NewTmuxManager(runner)

	extra, err := mgr.AttachReadOnly(
		context.Background(),
		testTmuxCfg(),
		"pod-test",
	)
	if err == nil {
		t.Fatalf("expected NOT_FOUND; got args: %v", extra)
	}

	var oerr *output.Error
	if !errors.As(err, &oerr) {
		t.Fatalf("want *output.Error; got %T: %v", err, err)
	}
	if oerr.Code != output.CodeNotFound {
		t.Errorf(
			"Code = %q; want %q",
			oerr.Code, output.CodeNotFound,
		)
	}
	if oerr.ExitCode != 3 {
		t.Errorf("ExitCode = %d; want 3", oerr.ExitCode)
	}
	if !strings.Contains(oerr.Message, "pod-test") {
		t.Errorf(
			"Message %q should echo the session",
			oerr.Message,
		)
	}
	if oerr.SuggestedFix == "" {
		t.Error("SuggestedFix must not be empty")
	}
	if !strings.Contains(oerr.SuggestedFix, "pod ssh") {
		t.Errorf(
			"SuggestedFix %q should point at `pod ssh`",
			oerr.SuggestedFix,
		)
	}

	for _, c := range runner.Calls {
		if strings.Contains(c.String(), "new-session") {
			t.Fatalf(
				"must not create a session; got call: %s",
				c.String(),
			)
		}
	}
}

func TestTmuxManager_AttachReadOnly_InvalidName(
	t *testing.T,
) {
	runner := NewFakeRunner()
	mgr := NewTmuxManager(runner)

	for _, name := range []string{
		"pod test", "pod;rm -rf /", "",
	} {
		_, err := mgr.AttachReadOnly(
			context.Background(), testTmuxCfg(), name,
		)
		if err == nil {
			t.Errorf("expected rejection for %q", name)
			continue
		}
		// Must be rejected by name validation directly, not
		// leaked out as a wrapped transport or NOT_FOUND
		// failure from the has-session probe.
		if !strings.Contains(
			err.Error(), "invalid tmux session name",
		) {
			t.Errorf(
				"%q: want name-guard error; got %v",
				name, err,
			)
		}
		if strings.Contains(err.Error(), "tmux check") {
			t.Errorf(
				"%q: guard must precede the probe; got %v",
				name, err,
			)
		}
	}
	if len(runner.Calls) != 0 {
		t.Errorf(
			"guard must run before ssh; calls = %v",
			runner.Calls,
		)
	}
}

func TestTmuxManager_AttachReadOnly_TransportError(
	t *testing.T,
) {
	runner := NewFakeRunner()
	runner.RunErr["ssh"] = errors.New("connection refused")
	mgr := NewTmuxManager(runner)

	_, err := mgr.AttachReadOnly(
		context.Background(),
		testTmuxCfg(),
		"pod-test",
	)
	if err == nil {
		t.Fatal("expected error for transport failure")
	}
	// A dead transport is not a missing session.
	var oerr *output.Error
	if errors.As(err, &oerr) {
		t.Fatalf(
			"transport failure must not be NOT_FOUND: %v",
			oerr,
		)
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("want wrapped cause; got %v", err)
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
