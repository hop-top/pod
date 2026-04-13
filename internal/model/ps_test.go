package model

import (
	"context"
	"testing"
)

func TestList_Empty(t *testing.T) {
	svc := NewService(NewRegistry())
	conn := newFakeConnector()
	instances, err := svc.List(
		context.Background(), "test-pod", conn,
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
	conn.execStdout["python"] = "started"
	conn.execStdout["curl"] = "ok"

	svc := NewService(NewRegistry())
	pod := testPod()

	opts := DefaultServeOpts()
	opts.MemoryPct = 50

	_, err := svc.Serve(
		context.Background(),
		"THUDM/GLM-4.5-9B-Chat", opts, pod, conn,
	)
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}

	instances, err := svc.List(
		context.Background(), "test-pod", conn,
	)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(instances) != 1 {
		t.Fatalf("len = %d, want 1", len(instances))
	}
	if instances[0].Status != StatusReady {
		t.Errorf("Status = %v, want ready",
			instances[0].Status)
	}
}

func TestHealth_NotFound(t *testing.T) {
	svc := NewService(NewRegistry())
	conn := newFakeConnector()
	_, err := svc.Health(
		context.Background(), "bogus", conn,
	)
	if err != ErrInstanceNotFound {
		t.Errorf("err = %v, want ErrInstanceNotFound", err)
	}
}

func TestHealth_Unhealthy(t *testing.T) {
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

	// curl returns error -> unhealthy.
	conn.execErr["curl"] = context.DeadlineExceeded
	status, _ := svc.Health(
		context.Background(), inst.ID, conn,
	)
	if status != StatusError {
		t.Errorf("Status = %v, want error", status)
	}
}
