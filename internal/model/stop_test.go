package model

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

func TestStop_SingleInstance(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["python"] = "started"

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

	err = svc.Stop(context.Background(), inst.ID, conn)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}

	instances := svc.Instances()
	stopped := instances[inst.ID]
	if stopped.Status != StatusStopped {
		t.Errorf("Status = %v, want stopped",
			stopped.Status)
	}
}

func TestStop_NotFound(t *testing.T) {
	svc := NewService(NewRegistry())
	conn := newFakeConnector()
	err := svc.Stop(
		context.Background(), "bogus", conn,
	)
	if err != ErrInstanceNotFound {
		t.Errorf("err = %v, want ErrInstanceNotFound", err)
	}
}

func TestStopAll(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["python"] = "started"

	svc := NewService(NewRegistry())
	pod := testPod()

	opts := DefaultServeOpts()
	opts.MemoryPct = 40

	_, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts, pod, conn,
	)
	if err != nil {
		t.Fatalf("Serve 1: %v", err)
	}
	_, err = svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts, pod, conn,
	)
	if err != nil {
		t.Fatalf("Serve 2: %v", err)
	}

	err = svc.StopAll(
		context.Background(), "test-pod", conn,
	)
	if err != nil {
		t.Fatalf("StopAll: %v", err)
	}

	for _, inst := range svc.Instances() {
		if inst.Status != StatusStopped {
			t.Errorf("instance %s: Status = %v, want stopped",
				inst.ID, inst.Status)
		}
	}
}

func TestStop_PortReuse(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["python"] = "started"

	svc := NewService(NewRegistry())
	pod := testPod()

	opts := DefaultServeOpts()
	opts.MemoryPct = 30

	inst1, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts, pod, conn,
	)
	if err != nil {
		t.Fatalf("Serve 1: %v", err)
	}
	_, err = svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts, pod, conn,
	)
	if err != nil {
		t.Fatalf("Serve 2: %v", err)
	}

	// Stop first instance.
	err = svc.Stop(context.Background(), inst1.ID, conn)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// Next serve should reuse the freed port.
	inst3, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts, pod, conn,
	)
	if err != nil {
		t.Fatalf("Serve 3: %v", err)
	}
	if inst3.Port != inst1.Port {
		t.Errorf("port = %d, want %d (reused)",
			inst3.Port, inst1.Port)
	}
}

func TestStop_SendsKill(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["python"] = "PID: 12345\nstarted"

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
	if inst.PID != 12345 {
		t.Fatalf("PID = %d, want 12345", inst.PID)
	}

	_ = svc.Stop(context.Background(), inst.ID, conn)

	// Check kill command was sent.
	var found bool
	for _, cmd := range conn.calls {
		if strings.Contains(cmd, "kill 12345") {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected kill command for PID 12345")
	}
}

func TestStop_OtherPodUnaffected(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["python"] = "started"

	svc := NewService(NewRegistry())

	pod1 := testPod()
	pod2 := &domain.Pod{
		Name: "other-pod",
		Spec: domain.PodSpec{
			GPUs: domain.GPUSpec{Type: "H100", Count: 2},
		},
	}

	_, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat",
		DefaultServeOpts(),
		pod1, conn,
	)
	if err != nil {
		t.Fatalf("Serve pod1: %v", err)
	}
	_, err = svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat",
		DefaultServeOpts(),
		pod2, conn,
	)
	if err != nil {
		t.Fatalf("Serve pod2: %v", err)
	}

	err = svc.StopAll(
		context.Background(), "test-pod", conn,
	)
	if err != nil {
		t.Fatalf("StopAll: %v", err)
	}

	// other-pod instance should still be active.
	for _, inst := range svc.Instances() {
		if inst.PodName == "other-pod" &&
			inst.Status == StatusStopped {
			t.Error("other-pod instance should not be stopped")
		}
	}
}
