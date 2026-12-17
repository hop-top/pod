package mock

import (
	"context"
	"errors"
	"strings"
	"testing"

	kitdomain "hop.top/kit/go/runtime/domain"

	poddomain "hop.top/pod/internal/domain"
)

func newTestAdapter() *Adapter {
	sm := poddomain.NewPodStateMachine(nil)
	return New(nil, sm)
}

func TestMockAdapter_FullLifecycle(t *testing.T) {
	ctx := context.Background()
	a := newTestAdapter()

	// Create.
	pod, conn, err := a.Create(ctx, poddomain.PodSpec{
		Provider: poddomain.ProviderMock,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.Status != poddomain.StatusRunning {
		t.Errorf("status = %v, want running", pod.Status)
	}
	if conn == nil {
		t.Error("expected non-nil connector")
	}

	// Stop.
	if err := a.Stop(ctx, pod.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// Start.
	conn, err = a.Start(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if conn == nil {
		t.Error("expected non-nil connector on Start")
	}

	// Destroy.
	if err := a.Destroy(ctx, pod.ID, poddomain.DestroyOpts{}); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}

func TestMockAdapter_CustomName(t *testing.T) {
	ctx := context.Background()
	a := newTestAdapter()

	pod, _, err := a.Create(ctx, poddomain.PodSpec{
		Name: "my-pod",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.Name != "my-pod" {
		t.Errorf("name = %q, want %q", pod.Name, "my-pod")
	}
}

func TestMockAdapter_AutoName(t *testing.T) {
	ctx := context.Background()
	a := newTestAdapter()

	pod, _, err := a.Create(ctx, poddomain.PodSpec{})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// Without namer, falls back to ID.
	if pod.Name != pod.ID {
		t.Errorf("name = %q, want ID %q", pod.Name, pod.ID)
	}
}

func TestMockAdapter_NamerFunc(t *testing.T) {
	ctx := context.Background()
	namer := func(_ poddomain.PodSpec) (string, error) {
		return "fuzzy-tiger", nil
	}
	sm := poddomain.NewPodStateMachine(nil)
	a := New(namer, sm)

	pod, _, err := a.Create(ctx, poddomain.PodSpec{})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.Name != "fuzzy-tiger" {
		t.Errorf("name = %q, want %q", pod.Name, "fuzzy-tiger")
	}
}

func TestMockAdapter_InvalidTransition(t *testing.T) {
	ctx := context.Background()
	a := newTestAdapter()

	pod, _, _ := a.Create(ctx, poddomain.PodSpec{})

	// Running → Running (start on running pod) is invalid.
	_, err := a.Start(ctx, pod.ID)
	if err == nil {
		t.Fatal("expected error for running→running")
	}
	if !errors.Is(err, kitdomain.ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition, got: %v", err)
	}
}

func TestMockAdapter_DestroyNotFound(t *testing.T) {
	ctx := context.Background()
	a := newTestAdapter()

	err := a.Destroy(ctx, "nonexistent", poddomain.DestroyOpts{})
	if !errors.Is(err, kitdomain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
}

func TestMockAdapter_ConnectNotFound(t *testing.T) {
	ctx := context.Background()
	a := newTestAdapter()

	_, err := a.Connect(ctx, "nonexistent")
	if !errors.Is(err, kitdomain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
}

func TestMockAdapter_Provider(t *testing.T) {
	a := newTestAdapter()
	if a.Provider() != poddomain.ProviderMock {
		t.Errorf("Provider() = %v, want mock", a.Provider())
	}
}

// TestConnectorRefusesForwarding pins the mock as incapable of
// carrying a view.
//
// This is the assertion that keeps the suite honest. Every test in
// this repo and every conformance cassette runs on this adapter, and
// its Forward returns a closer over no tunnel. Were it to report
// itself capable, the display paths would attempt real work against a
// fake transport and a green run would mean nothing.
func TestConnectorRefusesForwarding(t *testing.T) {
	_, conn, err := newTestAdapter().Create(
		context.Background(),
		poddomain.PodSpec{
			Provider: poddomain.ProviderMock,
			Name:     "my-rig",
		},
	)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if poddomain.CanForward(conn) {
		t.Fatal("CanForward = true; the mock forwards nothing")
	}
}

func TestPlacementRefusedByMock(t *testing.T) {
	p := &poddomain.Placement{Firewalls: []string{"sg-1"}}
	err := poddomain.CheckPlacement(newTestAdapter(), p)
	if err == nil || !strings.Contains(err.Error(), "firewalls") {
		t.Fatalf("err = %v", err)
	}
}
