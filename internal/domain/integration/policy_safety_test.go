package integration

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"

	kitdomain "hop.top/kit/go/runtime/domain"

	"hop.top/pod/internal/adapter/mock"
	poddomain "hop.top/pod/internal/domain"
)

// countingPublisher routes Publish calls to a single subscriber
// callback. Pre-events are synchronous gates per kit's
// Service.publishPreValidated / publishPrePersisted contract,
// so a non-nil error returned by the callback vetoes the op.
type countingPublisher struct {
	on func(topic string, payload any) error
}

func (p *countingPublisher) Publish(_ context.Context, topic, _ string, payload any) error {
	if p.on != nil {
		return p.on(topic, payload)
	}
	return nil
}

// trackingMockAdapter wraps the in-memory mock adapter and counts
// invocations. Lets tests assert that vetoed ops never reach the
// adapter — the safety guarantee for the rest of this refactor.
type trackingMockAdapter struct {
	*mock.Adapter
	createCalls  atomic.Int32
	destroyCalls atomic.Int32
}

func newTrackingMock() *trackingMockAdapter {
	sm := poddomain.NewPodStateMachine(nil)
	return &trackingMockAdapter{Adapter: mock.New(nil, sm)}
}

func (a *trackingMockAdapter) Create(
	ctx context.Context, spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	a.createCalls.Add(1)
	return a.Adapter.Create(ctx, spec)
}

func (a *trackingMockAdapter) Destroy(
	ctx context.Context, id string, opts poddomain.DestroyOpts,
) error {
	a.destroyCalls.Add(1)
	return a.Adapter.Destroy(ctx, id, opts)
}

// TestSafety_PreValidatedVetoBlocksAdapterCreate is the safety
// guarantee that this whole refactor exists to provide: a
// pre_validated subscriber that returns an error MUST stop the
// operation before any cloud API call. With LifecycleRepository
// behind kit/domain.Service[Pod], the adapter is invoked inside
// repo.Create (step 4 in the kit ordering: pre_validated →
// validate → pre_persisted → repo.Create → audit/post). So a
// veto at step 1 means the adapter is never touched.
func TestSafety_PreValidatedVetoBlocksAdapterCreate(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "safety.db")

	veto := errors.New("policy: deny")
	pub := &countingPublisher{
		on: func(topic string, _ any) error {
			if topic == "kit.runtime.entity.pre_validated" {
				return veto
			}
			return nil
		},
	}

	tracking := newTrackingMock()
	comp, err := poddomain.Bootstrap(dbPath, pub, tracking)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	pod := &poddomain.Pod{Spec: poddomain.PodSpec{
		Provider: poddomain.ProviderMock,
		Name:     "blocked",
	}}
	err = comp.Service.Create(ctx, pod)
	if err == nil {
		t.Fatal("expected veto error")
	}
	if !errors.Is(err, veto) {
		t.Errorf("expected wrapped veto, got: %v", err)
	}

	if got := tracking.createCalls.Load(); got != 0 {
		t.Errorf("adapter.Create invoked %d times — pre_validated"+
			" veto did NOT prevent cloud call. This is the bug"+
			" this test exists to catch.", got)
	}

	// And no row was persisted either.
	pods, err := comp.Service.List(ctx, kitdomain.Query{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(pods) != 0 {
		t.Errorf("expected no pods persisted after veto, got %d", len(pods))
	}
}

// TestSafety_PrePersistedVetoBlocksAdapterCreate exercises the
// second pre-event seam. Validation has already run; pre_persisted
// vetoes BEFORE LifecycleRepository.Create (and therefore before
// the adapter call). Important because some policies need the
// validated entity to make a decision.
func TestSafety_PrePersistedVetoBlocksAdapterCreate(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "safety.db")

	veto := errors.New("policy: deny")
	pub := &countingPublisher{
		on: func(topic string, _ any) error {
			if topic == "kit.runtime.entity.pre_persisted" {
				return veto
			}
			return nil
		},
	}

	tracking := newTrackingMock()
	comp, err := poddomain.Bootstrap(dbPath, pub, tracking)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	pod := &poddomain.Pod{Spec: poddomain.PodSpec{
		Provider: poddomain.ProviderMock,
		Name:     "blocked",
	}}
	err = comp.Service.Create(ctx, pod)
	if err == nil {
		t.Fatal("expected veto error")
	}
	if !errors.Is(err, veto) {
		t.Errorf("expected wrapped veto, got: %v", err)
	}
	if got := tracking.createCalls.Load(); got != 0 {
		t.Errorf("adapter.Create invoked %d times — pre_persisted"+
			" veto did NOT prevent cloud call.", got)
	}
}

// TestSafety_PreValidatedVetoBlocksAdapterDestroy proves the
// same guarantee for Delete: a pre_validated veto stops adapter
// cloud teardown. Destroy is destructive and irreversible on
// real clouds — pre-event ordering matters at least as much
// here as on Create.
func TestSafety_PreValidatedVetoBlocksAdapterDestroy(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "safety.db")

	// Two-phase publisher: nil during setup, switches to veto
	// for the destroy. Lets us seed a pod via Service.Create
	// without the publisher tripping itself.
	var vetoActive atomic.Bool
	veto := errors.New("policy: deny destroy")
	pub := &countingPublisher{
		on: func(topic string, _ any) error {
			if vetoActive.Load() && topic == "kit.runtime.entity.pre_validated" {
				return veto
			}
			return nil
		},
	}

	tracking := newTrackingMock()
	comp, err := poddomain.Bootstrap(dbPath, pub, tracking)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	// Seed.
	pod := &poddomain.Pod{Spec: poddomain.PodSpec{
		Provider: poddomain.ProviderMock,
		Name:     "to-destroy",
	}}
	if err := comp.Service.Create(ctx, pod); err != nil {
		t.Fatalf("Service.Create: %v", err)
	}
	if got := tracking.createCalls.Load(); got != 1 {
		t.Fatalf("setup: adapter.Create calls = %d, want 1", got)
	}

	// Now arm the veto and try to destroy.
	vetoActive.Store(true)
	err = comp.Service.Delete(ctx, pod.ID)
	if err == nil {
		t.Fatal("expected veto on destroy")
	}
	if !errors.Is(err, veto) {
		t.Errorf("expected wrapped veto, got: %v", err)
	}
	if got := tracking.destroyCalls.Load(); got != 0 {
		t.Errorf("adapter.Destroy invoked %d times — pre_validated"+
			" veto did NOT prevent cloud teardown.", got)
	}

	// And the pod is still there in active state.
	got, err := comp.Service.Get(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Get after vetoed destroy: %v", err)
	}
	if got.Status == poddomain.StatusDestroyed {
		t.Errorf("pod was soft-marked destroyed despite veto")
	}
}
