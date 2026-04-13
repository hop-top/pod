package model

import (
	"context"
	"io"
	"testing"
)

func TestLogs_WithPID(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["python"] = "PID: 999\nstarted"
	conn.execStdout["tail"] = "log line 1\nlog line 2\n"

	svc := NewService(NewRegistry())
	pod := testPod()

	inst, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat",
		DefaultServeOpts(),
		pod, conn,
	)
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if inst.PID != 999 {
		t.Fatalf("PID = %d, want 999", inst.PID)
	}

	reader, err := svc.Logs(
		context.Background(), inst.ID, false, conn,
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
	svc := NewService(NewRegistry())
	conn := newFakeConnector()
	_, err := svc.Logs(
		context.Background(), "bogus", false, conn,
	)
	if err != ErrInstanceNotFound {
		t.Errorf("err = %v, want ErrInstanceNotFound", err)
	}
}

func TestLogsCommand_Follow(t *testing.T) {
	cmd := logsCommand(123, true)
	if cmd != "tail -f /proc/123/fd/1 2>/dev/null" {
		t.Errorf("cmd = %q", cmd)
	}
}

func TestLogsCommand_NoFollow(t *testing.T) {
	cmd := logsCommand(123, false)
	if cmd != "tail -n 100 /proc/123/fd/1 2>/dev/null" {
		t.Errorf("cmd = %q", cmd)
	}
}

func TestLogsCommand_NoPID(t *testing.T) {
	cmd := logsCommand(0, false)
	if cmd != "tail -n 100 /tmp/vllm.log 2>/dev/null" {
		t.Errorf("cmd = %q", cmd)
	}
}
