package domain

import (
	"context"
	"errors"
	"testing"
	"time"

	kitdomain "hop.top/kit/go/runtime/domain"
)

// LifecycleRepository had no coverage at all, despite being the
// component every verb dispatches through: it is what puts the
// adapter call BEHIND the Service's pre_validated / pre_persisted
// seams, which is the property that stops a vetoed operation from
// incurring cloud cost. The ordering assertions below are the point
// of the file; the happy paths mostly exist to make the ordering
// assertions meaningful.
//
// These use a real SQLite store (openTestStore) and fake only the
// adapter, so persistence is genuinely exercised rather than mocked.

// recordingAdapter records the order of calls and can be told to
// fail at a chosen step.
type recordingAdapter struct {
	stubAdapter
	calls      []string
	created    *Pod
	createErr  error
	destroyErr error
	gotOpts    DestroyOpts
	gotDestroy string
	gotOv      map[string]any
}

func (a *recordingAdapter) Create(_ context.Context, spec PodSpec) (*Pod, Connector, error) {
	a.calls = append(a.calls, "adapter.Create")
	if a.createErr != nil {
		return nil, nil, a.createErr
	}
	p := a.created
	if p == nil {
		now := time.Now().UTC().Truncate(time.Second)
		p = &Pod{
			ID:        "adapter-minted-id",
			Name:      "adapter-minted-name",
			Spec:      spec,
			Status:    StatusRunning,
			CreatedAt: now,
			UpdatedAt: now,
		}
	}
	return p, nil, nil
}

func (a *recordingAdapter) Destroy(ctx context.Context, id string, opts DestroyOpts) error {
	a.calls = append(a.calls, "adapter.Destroy")
	a.gotDestroy = id
	a.gotOpts = opts
	a.gotOv = OverridesFromContext(ctx)
	return a.destroyErr
}

// Start/Stop/Connect are recorded too, not inherited from
// stubAdapter. Inheriting them silently defeats the read-path
// assertion below: a Get that dispatched to Connect would land on the
// embedded stub, record nothing, and pass. Verified by mutation --
// with these absent, adding a Connect call to Get goes undetected.
func (a *recordingAdapter) Start(_ context.Context, _ string) (Connector, error) {
	a.calls = append(a.calls, "adapter.Start")
	return nil, nil
}

func (a *recordingAdapter) Stop(_ context.Context, _ string) error {
	a.calls = append(a.calls, "adapter.Stop")
	return nil
}

func (a *recordingAdapter) Connect(_ context.Context, _ string) (Connector, error) {
	a.calls = append(a.calls, "adapter.Connect")
	return nil, nil
}

// newLifecycle wires a real store to a registry holding one adapter.
func newLifecycle(t *testing.T, a Adapter) (*LifecycleRepository, *SQLitePodRepository) {
	t.Helper()
	store := openTestStore(t)
	reg := NewRegistry()
	reg.Register(a)
	return NewLifecycleRepository(store, reg), store
}

func TestLifecycle_CreateDispatchesThenPersists(t *testing.T) {
	ctx := context.Background()
	a := &recordingAdapter{stubAdapter: stubAdapter{provider: ProviderMock}}
	repo, store := newLifecycle(t, a)

	pod := &Pod{Spec: PodSpec{Provider: ProviderMock, Name: "req-name"}}
	if err := repo.Create(ctx, pod); err != nil {
		t.Fatalf("Create: %v", err)
	}

	// The adapter mints the identity; Create must copy those fields
	// onto the caller's pod so the Service publishes the live ID.
	if pod.ID != "adapter-minted-id" {
		t.Errorf("pod.ID = %q, want the adapter-minted id", pod.ID)
	}

	// And it must actually be in the store under that id.
	got, err := store.Get(ctx, "adapter-minted-id")
	if err != nil {
		t.Fatalf("store.Get after Create: %v", err)
	}
	if got.Name != "adapter-minted-name" {
		t.Errorf("persisted Name = %q, want adapter-minted-name", got.Name)
	}
}

// TestLifecycle_CreateDoesNotPersistWhenAdapterFails is the
// cost-safety invariant in the other direction: a failed provision
// must not leave a local row claiming the pod exists.
func TestLifecycle_CreateDoesNotPersistWhenAdapterFails(t *testing.T) {
	ctx := context.Background()
	a := &recordingAdapter{
		stubAdapter: stubAdapter{provider: ProviderMock},
		createErr:   errors.New("provision refused"),
	}
	repo, store := newLifecycle(t, a)

	pod := &Pod{Spec: PodSpec{Provider: ProviderMock, Name: "doomed"}}
	err := repo.Create(ctx, pod)
	if err == nil {
		t.Fatal("Create succeeded despite adapter failure")
	}

	all, err := store.List(ctx, kitdomain.Query{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 0 {
		t.Errorf("failed Create persisted %d rows, want 0", len(all))
	}
}

func TestLifecycle_CreateRejectsNilPod(t *testing.T) {
	a := &recordingAdapter{stubAdapter: stubAdapter{provider: ProviderMock}}
	repo, _ := newLifecycle(t, a)

	if err := repo.Create(context.Background(), nil); err == nil {
		t.Fatal("Create(nil) succeeded, want error")
	}
	if len(a.calls) != 0 {
		t.Errorf("nil pod still reached the adapter: %v", a.calls)
	}
}

func TestLifecycle_CreateUnknownProviderDoesNotDispatch(t *testing.T) {
	a := &recordingAdapter{stubAdapter: stubAdapter{provider: ProviderMock}}
	repo, _ := newLifecycle(t, a)

	pod := &Pod{Spec: PodSpec{Provider: ProviderAWS}}
	if err := repo.Create(context.Background(), pod); err == nil {
		t.Fatal("Create with unregistered provider succeeded, want error")
	}
	if len(a.calls) != 0 {
		t.Errorf("unregistered provider still dispatched: %v", a.calls)
	}
}

// TestLifecycle_DeleteSoftMarks pins the documented semantics: the
// row is preserved so historical queries keep working, not SQL
// DELETE'd.
func TestLifecycle_DeleteSoftMarks(t *testing.T) {
	ctx := context.Background()
	a := &recordingAdapter{stubAdapter: stubAdapter{provider: ProviderMock}}
	repo, store := newLifecycle(t, a)

	pod := &Pod{Spec: PodSpec{Provider: ProviderMock}}
	if err := repo.Create(ctx, pod); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := repo.Delete(ctx, pod.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if a.gotDestroy != pod.ID {
		t.Errorf("adapter.Destroy got id %q, want %q", a.gotDestroy, pod.ID)
	}

	got, err := store.Get(ctx, pod.ID)
	if err != nil {
		t.Fatalf("row gone after Delete, want soft-mark: %v", err)
	}
	if got.Status != StatusDestroyed {
		t.Errorf("Status = %v, want %v", got.Status, StatusDestroyed)
	}
	if got.Active {
		t.Error("destroyed pod still Active")
	}
	if got.DestroyedAt == nil {
		t.Error("DestroyedAt not set")
	}
}

// TestLifecycle_DeleteDoesNotSoftMarkWhenAdapterFails is the other
// half of the ordering guarantee: if teardown failed, the local row
// must not claim the pod is destroyed -- that would strand a running,
// billing pod with no local record that it lives.
func TestLifecycle_DeleteDoesNotSoftMarkWhenAdapterFails(t *testing.T) {
	ctx := context.Background()
	a := &recordingAdapter{stubAdapter: stubAdapter{provider: ProviderMock}}
	repo, store := newLifecycle(t, a)

	pod := &Pod{Spec: PodSpec{Provider: ProviderMock}}
	if err := repo.Create(ctx, pod); err != nil {
		t.Fatalf("Create: %v", err)
	}

	a.destroyErr = errors.New("teardown refused")
	if err := repo.Delete(ctx, pod.ID); err == nil {
		t.Fatal("Delete succeeded despite adapter failure")
	}

	got, err := store.Get(ctx, pod.ID)
	if err != nil {
		t.Fatalf("store.Get: %v", err)
	}
	if got.Status == StatusDestroyed {
		t.Error("failed teardown still marked the pod destroyed")
	}
	if got.DestroyedAt != nil {
		t.Error("failed teardown set DestroyedAt")
	}
}

func TestLifecycle_DeleteUnknownIDDoesNotDispatch(t *testing.T) {
	a := &recordingAdapter{stubAdapter: stubAdapter{provider: ProviderMock}}
	repo, _ := newLifecycle(t, a)

	if err := repo.Delete(context.Background(), "no-such-pod"); err == nil {
		t.Fatal("Delete of unknown id succeeded, want error")
	}
	if len(a.calls) != 0 {
		t.Errorf("unknown id still reached the adapter: %v", a.calls)
	}
}

// TestLifecycle_DestroyOptsRideOnContext covers the context-carried
// options seam. kit fixes Delete's signature at (ctx, id), so opts
// have nowhere else to travel; if the plumbing silently dropped them,
// a --force or keep-volumes flag would vanish with no error.
func TestLifecycle_DestroyOptsRideOnContext(t *testing.T) {
	ctx := context.Background()
	a := &recordingAdapter{stubAdapter: stubAdapter{provider: ProviderMock}}
	repo, _ := newLifecycle(t, a)

	pod := &Pod{Spec: PodSpec{Provider: ProviderMock}}
	if err := repo.Create(ctx, pod); err != nil {
		t.Fatalf("Create: %v", err)
	}

	want := DestroyOpts{Force: true}
	if err := repo.Delete(WithDestroyOpts(ctx, want), pod.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if a.gotOpts != want {
		t.Errorf("adapter got opts %+v, want %+v", a.gotOpts, want)
	}
}

// TestLifecycle_DestroyOptsDefaultWhenAbsent pins the documented
// zero-value fallback.
func TestLifecycle_DestroyOptsDefaultWhenAbsent(t *testing.T) {
	ctx := context.Background()
	a := &recordingAdapter{stubAdapter: stubAdapter{provider: ProviderMock}}
	repo, _ := newLifecycle(t, a)

	pod := &Pod{Spec: PodSpec{Provider: ProviderMock}}
	if err := repo.Create(ctx, pod); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.Delete(ctx, pod.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if a.gotOpts != (DestroyOpts{}) {
		t.Errorf("opts = %+v, want zero value", a.gotOpts)
	}
}

// TestLifecycle_ReadPathsDoNotDispatch pins that Get/List/Update stay
// local. A read that woke an adapter would turn `pod list` into a
// fleet of cloud API calls.
func TestLifecycle_ReadPathsDoNotDispatch(t *testing.T) {
	ctx := context.Background()
	a := &recordingAdapter{stubAdapter: stubAdapter{provider: ProviderMock}}
	repo, _ := newLifecycle(t, a)

	pod := &Pod{Spec: PodSpec{Provider: ProviderMock}}
	if err := repo.Create(ctx, pod); err != nil {
		t.Fatalf("Create: %v", err)
	}
	before := len(a.calls)

	if _, err := repo.Get(ctx, pod.ID); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if _, err := repo.List(ctx, kitdomain.Query{}); err != nil {
		t.Fatalf("List: %v", err)
	}
	pod.Name = "renamed"
	if err := repo.Update(ctx, pod); err != nil {
		t.Fatalf("Update: %v", err)
	}

	if len(a.calls) != before {
		t.Errorf("read/update path dispatched to adapter: %v", a.calls[before:])
	}
}

// Delete reaches the adapter without any caller in the path
// holding the pod at dispatch time — kit fixes Service.Delete at
// (ctx, id). The repository does the store.Get, so it is the one
// place that can attach the stored pod's Spec.Overrides to ctx
// before adapter.Destroy (gcloud reads gcp.project from it; an
// unthreaded ctx sends the teardown to the ambient project).
func TestLifecycle_DeleteThreadsSpecOverrides(t *testing.T) {
	ctx := context.Background()
	a := &recordingAdapter{stubAdapter: stubAdapter{provider: ProviderMock}}
	repo, _ := newLifecycle(t, a)

	pod := &Pod{Spec: PodSpec{
		Provider:  ProviderMock,
		Overrides: map[string]any{"gcp.project": "proj-x"},
	}}
	if err := repo.Create(ctx, pod); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := repo.Delete(ctx, pod.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if a.gotOv == nil {
		t.Fatal("adapter.Destroy saw no spec overrides on ctx")
	}
	if p, _ := a.gotOv["gcp.project"].(string); p != "proj-x" {
		t.Errorf("gcp.project on ctx = %q, want proj-x", p)
	}
}
