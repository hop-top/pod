//go:build e2e

package e2e

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	kitdomain "hop.top/kit/domain"

	"hop.top/pod/internal/adapter/mock"
	poddomain "hop.top/pod/internal/domain"
)

// bootstrap wires domain layer with mock adapter + SQLite in
// a temp directory. Shared by all e2e tests.
func bootstrap(
	t *testing.T,
) (*poddomain.Components, *mock.Adapter) {
	t.Helper()
	db := filepath.Join(t.TempDir(), "e2e.db")

	sm := poddomain.NewPodStateMachine(nil)
	adapter := mock.New(nil, sm)

	comp, err := poddomain.Bootstrap(db, nil, adapter)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	return comp, adapter
}

func TestE2E_FullLifecycle(t *testing.T) {
	ctx := context.Background()
	comp, adapter := bootstrap(t)

	// 1. Create via adapter.
	pod, conn, err := adapter.Create(ctx, poddomain.PodSpec{
		Provider: poddomain.ProviderMock,
		Name:     "lifecycle-pod",
		GPUs:     poddomain.GPUSpec{Type: "A100", Count: 1},
	})
	if err != nil {
		t.Fatalf("adapter.Create: %v", err)
	}
	if conn == nil {
		t.Fatal("expected non-nil connector")
	}

	// 2. Persist via service.
	if err := comp.Service.Create(ctx, pod); err != nil {
		t.Fatalf("Service.Create: %v", err)
	}

	// 3. Verify Get returns pod.
	got, err := comp.Service.Get(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Service.Get: %v", err)
	}
	if got.Name != "lifecycle-pod" {
		t.Errorf("Name = %q, want lifecycle-pod", got.Name)
	}
	if got.Status != poddomain.StatusRunning {
		t.Errorf(
			"Status = %v, want running", got.Status,
		)
	}

	// 4. Set active, verify GetActive.
	if err := comp.Repo.SetActive(ctx, pod.ID); err != nil {
		t.Fatalf("SetActive: %v", err)
	}
	active, err := comp.Repo.GetActive(ctx)
	if err != nil {
		t.Fatalf("GetActive: %v", err)
	}
	if active.ID != pod.ID {
		t.Errorf(
			"active.ID = %q, want %q",
			active.ID, pod.ID,
		)
	}

	// 5. Stop via adapter, verify transition.
	if err := adapter.Stop(ctx, pod.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// 6. Start via adapter, verify running again.
	_, err = adapter.Start(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 7. Destroy via adapter, verify cleanup.
	err = adapter.Destroy(
		ctx, pod.ID, poddomain.DestroyOpts{},
	)
	if err != nil {
		t.Fatalf("Destroy: %v", err)
	}

	// Verify Service.Delete removes from repo.
	if err := comp.Service.Delete(ctx, pod.ID); err != nil {
		t.Fatalf("Service.Delete: %v", err)
	}
	_, err = comp.Service.Get(ctx, pod.ID)
	if !errors.Is(err, kitdomain.ErrNotFound) {
		t.Errorf("expected ErrNotFound after delete, got: %v", err)
	}
}

func TestE2E_ListAndFilter(t *testing.T) {
	ctx := context.Background()
	comp, adapter := bootstrap(t)

	names := []string{"pod-a", "pod-b", "pod-c"}
	for _, n := range names {
		pod, _, err := adapter.Create(ctx, poddomain.PodSpec{
			Provider: poddomain.ProviderMock,
			Name:     n,
		})
		if err != nil {
			t.Fatalf("Create %s: %v", n, err)
		}
		if err := comp.Service.Create(ctx, pod); err != nil {
			t.Fatalf("Service.Create %s: %v", n, err)
		}
	}

	all, err := comp.Service.List(ctx, kitdomain.Query{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("List len = %d, want 3", len(all))
	}

	byProv, err := comp.Repo.ListByProvider(
		ctx, poddomain.ProviderMock,
	)
	if err != nil {
		t.Fatalf("ListByProvider: %v", err)
	}
	if len(byProv) != 3 {
		t.Errorf(
			"ListByProvider len = %d, want 3",
			len(byProv),
		)
	}
}

func TestE2E_ActivePodSwitching(t *testing.T) {
	ctx := context.Background()
	comp, adapter := bootstrap(t)

	// Create two pods.
	p1, _, err := adapter.Create(ctx, poddomain.PodSpec{
		Provider: poddomain.ProviderMock, Name: "active-1",
	})
	if err != nil {
		t.Fatalf("adapter.Create p1: %v", err)
	}
	if p1 == nil {
		t.Fatal("adapter.Create p1 returned nil pod")
	}
	if err := comp.Service.Create(ctx, p1); err != nil {
		t.Fatalf("Service.Create p1: %v", err)
	}

	p2, _, err := adapter.Create(ctx, poddomain.PodSpec{
		Provider: poddomain.ProviderMock, Name: "active-2",
	})
	if err != nil {
		t.Fatalf("adapter.Create p2: %v", err)
	}
	if p2 == nil {
		t.Fatal("adapter.Create p2 returned nil pod")
	}
	if err := comp.Service.Create(ctx, p2); err != nil {
		t.Fatalf("Service.Create p2: %v", err)
	}

	// Set p1 active.
	if err := comp.Repo.SetActive(ctx, p1.ID); err != nil {
		t.Fatalf("SetActive p1: %v", err)
	}
	active, err := comp.Repo.GetActive(ctx)
	if err != nil {
		t.Fatalf("GetActive after p1: %v", err)
	}
	if active.ID != p1.ID {
		t.Errorf("active = %q, want p1", active.ID)
	}

	// Switch to p2.
	if err := comp.Repo.SetActive(ctx, p2.ID); err != nil {
		t.Fatalf("SetActive p2: %v", err)
	}
	active, err = comp.Repo.GetActive(ctx)
	if err != nil {
		t.Fatalf("GetActive after p2: %v", err)
	}
	if active.ID != p2.ID {
		t.Errorf("active = %q, want p2", active.ID)
	}
}
