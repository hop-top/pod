package model

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

func TestStop_SingleInstance(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 1\nstarted"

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

	err = svc.Stop(context.Background(), inst.ID)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}

	instances := svc.Instances()
	stopped := instances[inst.ID]
	if stopped.Status != StatusStopped {
		t.Errorf(
			"Status = %v, want stopped",
			stopped.Status,
		)
	}
}

func TestStop_NotFound(t *testing.T) {
	conn := newFakeConnector()
	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	err := svc.Stop(context.Background(), "bogus")
	if err != ErrInstanceNotFound {
		t.Errorf(
			"err = %v, want ErrInstanceNotFound", err,
		)
	}
}

func TestStopAll(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 1\nstarted"

	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	opts := DefaultServeOpts()
	opts.MemoryPct = 40

	_, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err != nil {
		t.Fatalf("Serve 1: %v", err)
	}
	_, err = svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err != nil {
		t.Fatalf("Serve 2: %v", err)
	}

	err = svc.StopAll(
		context.Background(), "test-pod",
	)
	if err != nil {
		t.Fatalf("StopAll: %v", err)
	}

	for _, inst := range svc.Instances() {
		if inst.Status != StatusStopped {
			t.Errorf(
				"instance %s: Status = %v, "+
					"want stopped",
				inst.ID, inst.Status,
			)
		}
	}
}

func TestStop_PortReuse(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 1\nstarted"

	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	opts := DefaultServeOpts()
	opts.MemoryPct = 30

	inst1, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err != nil {
		t.Fatalf("Serve 1: %v", err)
	}
	_, err = svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err != nil {
		t.Fatalf("Serve 2: %v", err)
	}

	err = svc.Stop(context.Background(), inst1.ID)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}

	inst3, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err != nil {
		t.Fatalf("Serve 3: %v", err)
	}
	if inst3.Port != inst1.Port {
		t.Errorf(
			"port = %d, want %d (reused)",
			inst3.Port, inst1.Port,
		)
	}
}

func TestStop_SendsKill(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 12345\nstarted"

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
	if inst.PID != 12345 {
		t.Fatalf("PID = %d, want 12345", inst.PID)
	}

	_ = svc.Stop(context.Background(), inst.ID)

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

func TestStop_KillError_NoPortFree(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 555\nstarted"
	conn.execErr["kill 555"] = errors.New(
		"operation not permitted",
	)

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

	err = svc.Stop(context.Background(), inst.ID)
	if err == nil {
		t.Fatal("expected error when kill fails")
	}

	// Port should NOT be freed on kill failure.
	instances := svc.Instances()
	if instances[inst.ID].Status == StatusStopped {
		t.Error(
			"status should not be stopped on kill failure",
		)
	}
}

func TestStop_OtherPodUnaffected(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 1\nstarted"

	pod1 := testPod()
	svc1 := NewService(NewRegistry(), conn, pod1)

	pod2 := &domain.Pod{
		Name: "other-pod",
		Spec: domain.PodSpec{
			GPUs: domain.GPUSpec{
				Type: "H100", Count: 2,
			},
		},
	}
	svc2 := NewService(NewRegistry(), conn, pod2)

	_, err := svc1.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat",
		DefaultServeOpts(),
	)
	if err != nil {
		t.Fatalf("Serve pod1: %v", err)
	}
	_, err = svc2.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat",
		DefaultServeOpts(),
	)
	if err != nil {
		t.Fatalf("Serve pod2: %v", err)
	}

	err = svc1.StopAll(
		context.Background(), "test-pod",
	)
	if err != nil {
		t.Fatalf("StopAll: %v", err)
	}

	for _, inst := range svc2.Instances() {
		if inst.PodName == "other-pod" &&
			inst.Status == StatusStopped {
			t.Error(
				"other-pod instance should not " +
					"be stopped",
			)
		}
	}
}
