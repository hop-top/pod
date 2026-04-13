package model

import (
	"context"
	"io"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

// fakeConnector is a test double for domain.Connector.
type fakeConnector struct {
	execStdout map[string]string
	execStderr map[string]string
	execErr    map[string]error
	calls      []string
}

func newFakeConnector() *fakeConnector {
	return &fakeConnector{
		execStdout: make(map[string]string),
		execStderr: make(map[string]string),
		execErr:    make(map[string]error),
	}
}

func (c *fakeConnector) Exec(
	_ context.Context, cmd string,
) (string, string, error) {
	c.calls = append(c.calls, cmd)
	for k, v := range c.execErr {
		if strings.HasPrefix(cmd, k) ||
			strings.Contains(cmd, k) {
			return c.execStdout[k],
				c.execStderr[k], v
		}
	}
	for k, v := range c.execStdout {
		if strings.HasPrefix(cmd, k) ||
			strings.Contains(cmd, k) {
			return v, c.execStderr[k], nil
		}
	}
	return "", "", nil
}

func (c *fakeConnector) Upload(
	_ context.Context, _, _ string,
) error {
	return nil
}

func (c *fakeConnector) Download(
	_ context.Context, _, _ string,
) error {
	return nil
}

func (c *fakeConnector) Forward(
	_ context.Context, _, _ int,
) (io.Closer, error) {
	return io.NopCloser(nil), nil
}

func (c *fakeConnector) SSHConfig() *domain.SSHConfig {
	return nil
}

func testPod() *domain.Pod {
	return &domain.Pod{
		Name: "test-pod",
		Spec: domain.PodSpec{
			GPUs: domain.GPUSpec{
				Type: "H100", Count: 2,
			},
		},
	}
}

func TestServe_KnownModel(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 42\n" +
		"Uvicorn running on http://0.0.0.0:8741"

	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	inst, err := svc.Serve(
		context.Background(),
		"Qwen/Qwen2.5-Coder-32B-Instruct",
		DefaultServeOpts(),
	)
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if inst.Status != StatusReady {
		t.Errorf(
			"Status = %v, want ready", inst.Status,
		)
	}
	if inst.Port != BasePort {
		t.Errorf(
			"Port = %d, want %d",
			inst.Port, BasePort,
		)
	}
	if !strings.HasPrefix(inst.APIKey, "sk-pod-") {
		t.Errorf(
			"APIKey = %q, want sk-pod- prefix",
			inst.APIKey,
		)
	}
	if inst.PodName != "test-pod" {
		t.Errorf(
			"PodName = %q, want test-pod",
			inst.PodName,
		)
	}
	if len(conn.calls) == 0 {
		t.Fatal("no exec calls recorded")
	}
	cmd := conn.calls[0]
	if !strings.Contains(cmd, "--tool-call-parser") {
		t.Errorf(
			"command missing tool-call-parser: %s",
			cmd,
		)
	}
	if !strings.Contains(cmd, "hermes") {
		t.Errorf("command missing hermes: %s", cmd)
	}
	if !strings.HasPrefix(cmd, "nohup ") {
		t.Errorf(
			"command should start with nohup: %s",
			cmd,
		)
	}
}

func TestServe_UnknownModel(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 1\nstarted"

	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	inst, err := svc.Serve(
		context.Background(),
		"some/unknown-model",
		DefaultServeOpts(),
	)
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if inst.Status != StatusStarting {
		t.Errorf(
			"Status = %v, want starting", inst.Status,
		)
	}
}

func TestServe_InvalidModelID(t *testing.T) {
	conn := newFakeConnector()
	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	_, err := svc.Serve(
		context.Background(),
		"bad model; rm -rf /",
		DefaultServeOpts(),
	)
	if err == nil {
		t.Fatal("expected error for invalid model ID")
	}
	if !strings.Contains(err.Error(), "invalid model") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestServe_InsufficientGPU(t *testing.T) {
	conn := newFakeConnector()
	pod := &domain.Pod{
		Name: "weak-pod",
		Spec: domain.PodSpec{
			GPUs: domain.GPUSpec{
				Type: "T4", Count: 1,
			},
		},
	}
	svc := NewService(NewRegistry(), conn, pod)

	_, err := svc.Serve(
		context.Background(),
		"Qwen/Qwen2.5-Coder-32B-Instruct",
		DefaultServeOpts(),
	)
	if err == nil {
		t.Fatal("expected hardware error")
	}
	if _, ok := err.(*HardwareError); !ok {
		t.Errorf("expected *HardwareError, got %T", err)
	}
}

func TestServe_SequentialPorts(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 1\n" +
		"Uvicorn running on http://0.0.0.0"

	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	opts := DefaultServeOpts()
	opts.MemoryPct = 50

	inst1, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err != nil {
		t.Fatalf("Serve 1: %v", err)
	}

	inst2, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err != nil {
		t.Fatalf("Serve 2: %v", err)
	}

	if inst1.Port == inst2.Port {
		t.Errorf(
			"ports should differ: %d == %d",
			inst1.Port, inst2.Port,
		)
	}
	if inst2.Port != BasePort+1 {
		t.Errorf(
			"second port = %d, want %d",
			inst2.Port, BasePort+1,
		)
	}
}

func TestServe_MemoryOvercommit(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 1\nstarted"

	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	opts := DefaultServeOpts()
	opts.MemoryPct = 60
	_, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err != nil {
		t.Fatalf("first serve: %v", err)
	}

	_, err = svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err == nil {
		t.Fatal("expected memory overcommit error")
	}
}

func TestServe_CustomGPUs(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 1\nstarted"

	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	opts := DefaultServeOpts()
	opts.GPUs = 1

	inst, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if inst.GPUs != 1 {
		t.Errorf("GPUs = %d, want 1", inst.GPUs)
	}
	cmd := conn.calls[0]
	if !strings.Contains(
		cmd, "--tensor-parallel-size 1",
	) {
		t.Errorf(
			"command missing GPU count: %s", cmd,
		)
	}
}

func TestServe_ExtraArgs(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 1\nstarted"

	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	opts := DefaultServeOpts()
	opts.ExtraArgs = []string{
		"--quantization", "awq",
	}

	_, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	cmd := conn.calls[0]
	// Extra args are now shell-escaped.
	if !strings.Contains(cmd, "'--quantization'") {
		t.Errorf(
			"command missing escaped extra args: %s",
			cmd,
		)
	}
	if !strings.Contains(cmd, "'awq'") {
		t.Errorf(
			"command missing escaped awq: %s", cmd,
		)
	}
}

func TestServe_BackgroundsCommand(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 99"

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

	cmd := conn.calls[0]
	if !strings.HasPrefix(cmd, "nohup ") {
		t.Errorf("expected nohup prefix: %s", cmd)
	}
	if !strings.Contains(cmd, "echo PID:$!") {
		t.Errorf(
			"expected PID echo suffix: %s", cmd,
		)
	}
	logPath := "/tmp/vllm-" + inst.ID + ".log"
	if !strings.Contains(cmd, logPath) {
		t.Errorf(
			"expected log path %s in cmd: %s",
			logPath, cmd,
		)
	}
	if inst.PID != 99 {
		t.Errorf("PID = %d, want 99", inst.PID)
	}
}

func TestShellEscape(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"simple", "'simple'"},
		{"it's", "'it'\\''s'"},
		{"a b", "'a b'"},
	}
	for _, tt := range tests {
		got := shellEscape(tt.in)
		if got != tt.want {
			t.Errorf(
				"shellEscape(%q) = %q, want %q",
				tt.in, got, tt.want,
			)
		}
	}
}
