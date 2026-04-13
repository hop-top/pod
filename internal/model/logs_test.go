package model

import (
	"context"
	"io"
	"testing"
)

func TestLogs_WithPID(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 999\nstarted"
	conn.execStdout["tail"] = "log line 1\nlog line 2\n"

	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	inst, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat",
		DefaultServeOpts(),
	)
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if inst.PID != 999 {
		t.Fatalf("PID = %d, want 999", inst.PID)
	}

	reader, err := svc.Logs(
		context.Background(), inst.ID, false,
	)
	if err != nil {
		t.Fatalf("Logs: %v", err)
	}
	data, _ := io.ReadAll(reader)
	if len(data) == 0 {
		t.Error("expected log output")
	}
}

func TestLogs_NotFound(t *testing.T) {
	conn := newFakeConnector()
	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	_, err := svc.Logs(
		context.Background(), "bogus", false,
	)
	if err != ErrInstanceNotFound {
		t.Errorf(
			"err = %v, want ErrInstanceNotFound", err,
		)
	}
}

func TestLogsCommand_Follow(t *testing.T) {
	cmd := logsCommand(123, "mdl-abc", true)
	want := "tail -f /proc/123/fd/1 2>/dev/null"
	if cmd != want {
		t.Errorf("cmd = %q, want %q", cmd, want)
	}
}

func TestLogsCommand_NoFollow(t *testing.T) {
	cmd := logsCommand(123, "mdl-abc", false)
	want := "tail -n 100 /proc/123/fd/1 2>/dev/null"
	if cmd != want {
		t.Errorf("cmd = %q, want %q", cmd, want)
	}
}

func TestLogsCommand_NoPID(t *testing.T) {
	cmd := logsCommand(0, "mdl-abc12345", false)
	want := "tail -n 100 " +
		"/tmp/vllm-mdl-abc12345.log 2>/dev/null"
	if cmd != want {
		t.Errorf("cmd = %q, want %q", cmd, want)
	}
}

func TestLogsCommand_NoPID_Follow(t *testing.T) {
	cmd := logsCommand(0, "mdl-abc12345", true)
	want := "tail -f " +
		"/tmp/vllm-mdl-abc12345.log 2>/dev/null"
	if cmd != want {
		t.Errorf("cmd = %q, want %q", cmd, want)
	}
}
