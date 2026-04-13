package integration

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	kitdomain "hop.top/kit/domain"

	"hop.top/pod/internal/adapter/mock"
	poddomain "hop.top/pod/internal/domain"
)

func bootstrapTest(t *testing.T) (*poddomain.Components, *mock.Adapter) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "integration.db")

	sm := poddomain.NewPodStateMachine(nil)
	mockAdapter := mock.New(nil, sm)

	comp, err := poddomain.Bootstrap(dbPath, nil, mockAdapter)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	return comp, mockAdapter
}

func TestIntegration_FullLifecycle(t *testing.T) {
	ctx := context.Background()
	comp, adapter := bootstrapTest(t)

	// Verify mock registered.
	got, err := comp.Registry.Get(poddomain.ProviderMock)
	if err != nil {
		t.Fatalf("Get mock: %v", err)
	}
	if got.Provider() != poddomain.ProviderMock {
		t.Errorf("provider = %v, want mock", got.Provider())
	}

	// Create via adapter, persist in repo.
	pod, _, err := adapter.Create(ctx, poddomain.PodSpec{
		Provider: poddomain.ProviderMock,
		Name:     "integ-pod",
		GPUs:     poddomain.GPUSpec{Type: "H100", Count: 2},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Persist in repo.
	if err := comp.Service.Create(ctx, pod); err != nil {
		t.Fatalf("Service.Create: %v", err)
	}

	// Get from repo.
	fetched, err := comp.Service.Get(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if fetched.Name != "integ-pod" {
		t.Errorf("Name = %q, want integ-pod", fetched.Name)
	}

	// List from repo.
	pods, err := comp.Service.List(ctx, kitdomain.Query{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(pods) != 1 {
		t.Fatalf("List = %d pods, want 1", len(pods))
	}

	// Set active.
	if err := comp.Repo.SetActive(ctx, pod.ID); err != nil {
		t.Fatalf("SetActive: %v", err)
	}
	active, err := comp.Repo.GetActive(ctx)
	if err != nil {
		t.Fatalf("GetActive: %v", err)
	}
	if active.ID != pod.ID {
		t.Errorf("active = %q, want %q", active.ID, pod.ID)
	}

	// Stop via adapter.
	if err := adapter.Stop(ctx, pod.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// Start via adapter.
	if _, err := adapter.Start(ctx, pod.ID); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Destroy via adapter.
	if err := adapter.Destroy(ctx, pod.ID, poddomain.DestroyOpts{}); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}

func TestIntegration_ValidationRejectsInvalid(t *testing.T) {
	ctx := context.Background()
	comp, _ := bootstrapTest(t)

	bad := &poddomain.Pod{
		ID:   "bad-1",
		Name: "invalid",
		Spec: poddomain.PodSpec{
			GPUs: poddomain.GPUSpec{Type: "H100", Count: 0},
		},
	}
	err := comp.Service.Create(ctx, bad)
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !errors.Is(err, kitdomain.ErrValidation) {
		t.Errorf("expected ErrValidation, got: %v", err)
	}
}

func TestIntegration_ListByProvider(t *testing.T) {
	ctx := context.Background()
	comp, adapter := bootstrapTest(t)

	p1, _, err := adapter.Create(ctx, poddomain.PodSpec{
		Provider: poddomain.ProviderMock, Name: "mock-1",
	})
	if err != nil {
		t.Fatalf("adapter.Create mock-1: %v", err)
	}
	if err := comp.Service.Create(ctx, p1); err != nil {
		t.Fatalf("Service.Create mock-1: %v", err)
	}

	p2, _, err := adapter.Create(ctx, poddomain.PodSpec{
		Provider: poddomain.ProviderMock, Name: "mock-2",
	})
	if err != nil {
		t.Fatalf("adapter.Create mock-2: %v", err)
	}
	if err := comp.Service.Create(ctx, p2); err != nil {
		t.Fatalf("Service.Create mock-2: %v", err)
	}

	pods, err := comp.Repo.ListByProvider(ctx, poddomain.ProviderMock)
	if err != nil {
		t.Fatalf("ListByProvider: %v", err)
	}
	if len(pods) != 2 {
		t.Errorf("expected 2, got %d", len(pods))
	}
}

func TestIntegration_DefaultAdapter(t *testing.T) {
	comp, _ := bootstrapTest(t)

	a, err := comp.Registry.Default()
	if err != nil {
		t.Fatalf("Default: %v", err)
	}
	if a.Provider() != poddomain.ProviderMock {
		t.Errorf("default = %v, want mock", a.Provider())
	}
}
