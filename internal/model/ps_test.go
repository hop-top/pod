package model

import (
	"context"
	"testing"
)

func TestList_Empty(t *testing.T) {
	conn := newFakeConnector()
	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	instances, err := svc.List(
		context.Background(), "test-pod",
	)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(instances) != 0 {
		t.Errorf("len = %d, want 0", len(instances))
	}
}

func TestList_WithInstances(t *testing.T) {
	conn := newFakeConnector()
	conn.execStdout["nohup"] = "PID: 1\nstarted"
	conn.execStdout["curl"] = "ok"

	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	opts := DefaultServeOpts()
	opts.MemoryPct = 50

	_, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts,
	)
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}

	instances, err := svc.List(
		context.Background(), "test-pod",
	)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(instances) != 1 {
		t.Fatalf("len = %d, want 1", len(instances))
	}
	if instances[0].Status != StatusReady {
		t.Errorf(
			"Status = %v, want ready",
			instances[0].Status,
		)
	}
}

func TestHealth_NotFound(t *testing.T) {
	conn := newFakeConnector()
	pod := testPod()
	svc := NewService(NewRegistry(), conn, pod)

	_, err := svc.Health(
		context.Background(), "bogus",
	)
	if err != ErrInstanceNotFound {
		t.Errorf(
			"err = %v, want ErrInstanceNotFound", err,
		)
	}
}

func TestHealth_Unhealthy(t *testing.T) {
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

	// curl returns error -> unhealthy.
	conn.execErr["curl"] = context.DeadlineExceeded
	status, _ := svc.Health(
		context.Background(), inst.ID,
	)
	if status != StatusError {
		t.Errorf("Status = %v, want error", status)
	}
}
