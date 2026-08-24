package domain

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	kitdomain "hop.top/kit/go/runtime/domain"
)

func openTestStore(t *testing.T) *SQLitePodRepository {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	repo, err := OpenPodStore(path)
	if err != nil {
		t.Fatalf("OpenPodStore: %v", err)
	}
	return repo
}

func testPod(id, name string) *Pod {
	now := time.Now().UTC().Truncate(time.Second)
	return &Pod{
		ID:        id,
		Name:      name,
		Spec:      PodSpec{Provider: ProviderMock},
		Status:    StatusRunning,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata:  map[string]string{"env": "test"},
	}
}

func TestSQLitePodRepo_CRUDRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo := openTestStore(t)

	p := testPod("p1", "test-pod")
	if err := repo.Create(ctx, p); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := repo.Get(ctx, "p1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Name != "test-pod" {
		t.Errorf("Name = %q, want %q", got.Name, "test-pod")
	}
	if got.Status != StatusRunning {
		t.Errorf("Status = %v, want running", got.Status)
	}
	if got.Metadata["env"] != "test" {
		t.Errorf("Metadata[env] = %q, want %q",
			got.Metadata["env"], "test")
	}
}

// TestSQLitePodRepo_ComputerUseRoundTrip proves the capability
// needs no schema migration: PodSpec is stored as JSON in
// spec_json, so the field survives a round trip when set and
// unmarshals to false when the stored blob predates it.
func TestSQLitePodRepo_ComputerUseRoundTrip(t *testing.T) {
	tests := []struct {
		name        string
		computerUse bool
	}{
		{name: "declared", computerUse: true},
		{name: "not declared", computerUse: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			repo := openTestStore(t)

			p := testPod("p1", "display-pod")
			p.Spec.ComputerUse = tt.computerUse
			if err := repo.Create(ctx, p); err != nil {
				t.Fatalf("Create: %v", err)
			}

			got, err := repo.Get(ctx, "p1")
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if got.Spec.ComputerUse != tt.computerUse {
				t.Errorf(
					"ComputerUse = %v, want %v",
					got.Spec.ComputerUse, tt.computerUse,
				)
			}
		})
	}
}

// TestSQLitePodRepo_ComputerUseAbsentFromStoredSpec covers rows
// written before the field existed: a spec_json blob with no
// computer_use key hydrates to false, no migration required.
func TestSQLitePodRepo_ComputerUseAbsentFromStoredSpec(t *testing.T) {
	var spec PodSpec
	legacy := `{"Provider":2,"Name":"legacy","Image":"ubuntu:22.04"}`
	if err := json.Unmarshal([]byte(legacy), &spec); err != nil {
		t.Fatalf("unmarshal legacy spec: %v", err)
	}
	if spec.ComputerUse {
		t.Error("ComputerUse = true, want false for legacy spec")
	}
	if spec.Name != "legacy" {
		t.Errorf("Name = %q, want legacy", spec.Name)
	}
}

func TestSQLitePodRepo_GetNotFound(t *testing.T) {
	ctx := context.Background()
	repo := openTestStore(t)

	_, err := repo.Get(ctx, "nope")
	if !errors.Is(err, kitdomain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
}

func TestSQLitePodRepo_ListByProvider(t *testing.T) {
	ctx := context.Background()
	repo := openTestStore(t)

	p1 := testPod("p1", "mock-pod")
	p1.Spec.Provider = ProviderMock
	p2 := testPod("p2", "ssh-pod")
	p2.Spec.Provider = ProviderSSH

	if err := repo.Create(ctx, p1); err != nil {
		t.Fatalf("Create p1: %v", err)
	}
	if err := repo.Create(ctx, p2); err != nil {
		t.Fatalf("Create p2: %v", err)
	}

	pods, err := repo.ListByProvider(ctx, ProviderMock)
	if err != nil {
		t.Fatalf("ListByProvider: %v", err)
	}
	if len(pods) != 1 {
		t.Fatalf("expected 1, got %d", len(pods))
	}
	if pods[0].Name != "mock-pod" {
		t.Errorf("Name = %q, want mock-pod", pods[0].Name)
	}
}

func TestSQLitePodRepo_ActiveToggle(t *testing.T) {
	ctx := context.Background()
	repo := openTestStore(t)

	p1 := testPod("p1", "first")
	p2 := testPod("p2", "second")
	repo.Create(ctx, p1)
	repo.Create(ctx, p2)

	// Set p1 active.
	if err := repo.SetActive(ctx, "p1"); err != nil {
		t.Fatalf("SetActive p1: %v", err)
	}
	active, err := repo.GetActive(ctx)
	if err != nil {
		t.Fatalf("GetActive: %v", err)
	}
	if active.ID != "p1" {
		t.Errorf("active = %q, want p1", active.ID)
	}

	// Switch to p2.
	if err := repo.SetActive(ctx, "p2"); err != nil {
		t.Fatalf("SetActive p2: %v", err)
	}
	active, err = repo.GetActive(ctx)
	if err != nil {
		t.Fatalf("GetActive: %v", err)
	}
	if active.ID != "p2" {
		t.Errorf("active = %q, want p2", active.ID)
	}
}

func TestSQLitePodRepo_SetActiveNotFound(t *testing.T) {
	ctx := context.Background()
	repo := openTestStore(t)

	err := repo.SetActive(ctx, "nonexistent")
	if !errors.Is(err, kitdomain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
}

func TestSQLitePodRepo_SetActiveDestroyed(t *testing.T) {
	ctx := context.Background()
	repo := openTestStore(t)

	p := testPod("p1", "dead-pod")
	p.Status = StatusDestroyed
	repo.Create(ctx, p)

	err := repo.SetActive(ctx, "p1")
	if !errors.Is(err, kitdomain.ErrNotFound) {
		t.Errorf("expected ErrNotFound for destroyed, got: %v", err)
	}
}

func TestSQLitePodRepo_GetActiveEmpty(t *testing.T) {
	ctx := context.Background()
	repo := openTestStore(t)

	_, err := repo.GetActive(ctx)
	if !errors.Is(err, kitdomain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
}

func TestSQLitePodRepo_Update(t *testing.T) {
	ctx := context.Background()
	repo := openTestStore(t)

	p := testPod("p1", "original")
	repo.Create(ctx, p)

	p.Name = "renamed"
	p.Status = StatusStopped
	if err := repo.Update(ctx, p); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got, _ := repo.Get(ctx, "p1")
	if got.Name != "renamed" {
		t.Errorf("Name = %q, want renamed", got.Name)
	}
	if got.Status != StatusStopped {
		t.Errorf("Status = %v, want stopped", got.Status)
	}
}

func TestSQLitePodRepo_Delete(t *testing.T) {
	ctx := context.Background()
	repo := openTestStore(t)

	p := testPod("p1", "doomed")
	repo.Create(ctx, p)

	if err := repo.Delete(ctx, "p1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err := repo.Get(ctx, "p1")
	if !errors.Is(err, kitdomain.ErrNotFound) {
		t.Errorf("expected ErrNotFound after delete, got: %v", err)
	}
}
