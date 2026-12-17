package domain

import (
	"context"
	"fmt"
	"time"

	kitdomain "hop.top/kit/go/runtime/domain"
)

// destroyOptsKey carries DestroyOpts through Service.Delete via
// context. The Service's Delete signature is fixed by kit
// (ctx, id), so per-op options ride on context.
type destroyOptsKey struct{}

// WithDestroyOpts attaches DestroyOpts to ctx for downstream
// LifecycleRepository.Delete to read.
func WithDestroyOpts(ctx context.Context, opts DestroyOpts) context.Context {
	return context.WithValue(ctx, destroyOptsKey{}, opts)
}

// destroyOptsFromContext extracts DestroyOpts from ctx, returning
// a zero value when not set.
func destroyOptsFromContext(ctx context.Context) DestroyOpts {
	if v, ok := ctx.Value(destroyOptsKey{}).(DestroyOpts); ok {
		return v
	}
	return DestroyOpts{}
}

// Compile-time check.
var _ kitdomain.Repository[Pod] = (*LifecycleRepository)(nil)

// LifecycleRepository is the dispatch wrapper that turns a
// per-provider Adapter map plus a local Pod store into a single
// kit/domain.Repository[Pod]. By using this as the repository
// passed to kit/domain.NewService[Pod], every cloud-mutating
// operation (adapter.Create / adapter.Destroy) sits BEHIND the
// Service's pre_validated and pre_persisted seams — so a policy
// subscriber that vetoes either seam aborts the operation BEFORE
// any cloud API call (and therefore before any cost is incurred).
//
// Read paths (Get, List) and Update forward to the underlying
// store without touching adapters. Update intentionally stays
// local-only here: stop/start/destroy adapter dispatch through
// Update is a deliberate follow-up; this commit covers Create
// and Delete (the two ops the brief calls out as cost-bearing).
type LifecycleRepository struct {
	store    PodRepository
	registry *Registry
}

// NewLifecycleRepository returns a Repository[Pod] whose Create
// dispatches to the per-provider adapter before persisting, and
// whose Delete dispatches to the per-provider adapter before
// soft-marking the local row.
func NewLifecycleRepository(store PodRepository, reg *Registry) *LifecycleRepository {
	return &LifecycleRepository{store: store, registry: reg}
}

// Create dispatches to the adapter for pod.Spec.Provider, then
// persists the adapter-populated Pod to the local store.
//
// On entry pod.Spec must be set. The adapter mints ID, Name (if
// empty), Status, timestamps, and metadata; this method copies
// those fields onto the caller-supplied *Pod so the Service can
// publish post-events with the live ID.
func (r *LifecycleRepository) Create(ctx context.Context, pod *Pod) error {
	if pod == nil {
		return fmt.Errorf("lifecycle: pod is nil")
	}
	adapter, err := r.registry.Get(pod.Spec.Provider)
	if err != nil {
		return fmt.Errorf("lifecycle: %w", err)
	}
	if err := CheckPlacement(adapter, pod.Spec.Placement); err != nil {
		return fmt.Errorf("lifecycle: %w", err)
	}
	created, _, err := adapter.Create(ctx, pod.Spec)
	if err != nil {
		return fmt.Errorf("lifecycle: adapter create: %w", err)
	}
	// Copy adapter-minted fields onto the caller-supplied pod
	// so the Service sees the live ID after repo.Create returns.
	*pod = *created
	if err := r.store.Create(ctx, pod); err != nil {
		return fmt.Errorf("lifecycle: persist: %w", err)
	}
	return nil
}

// Get forwards to the local store.
func (r *LifecycleRepository) Get(ctx context.Context, id string) (*Pod, error) {
	return r.store.Get(ctx, id)
}

// List forwards to the local store.
func (r *LifecycleRepository) List(ctx context.Context, q kitdomain.Query) ([]Pod, error) {
	return r.store.List(ctx, q)
}

// Update applies a state delta. When the caller flips Status to a
// new value the LifecycleRepository dispatches the matching adapter
// op (Stop / Start) BEFORE persisting the new row, so policy guards
// on pre_persisted veto adapter calls just like Create / Delete.
//
// Status transitions handled here:
//
//   - any → StatusStopped   : adapter.Stop
//   - any → StatusRunning   : adapter.Start (when previous was Stopped)
//
// All other Update calls (metadata-only edits, name change, etc.)
// skip the adapter and only touch the local store.
func (r *LifecycleRepository) Update(ctx context.Context, pod *Pod) error {
	if pod == nil {
		return fmt.Errorf("lifecycle: pod is nil")
	}
	prev, err := r.store.Get(ctx, pod.ID)
	if err != nil {
		// No prior row — fall back to local persist. The Service
		// won't normally Update an unknown ID, but defensive code
		// keeps this path predictable for tests.
		return r.store.Update(ctx, pod)
	}
	// Detect a status delta. Only adapter-dispatch when the new
	// status differs from the persisted one — otherwise repeated
	// metadata Updates would page the cloud needlessly.
	if pod.Status != prev.Status {
		adapter, gerr := r.registry.Get(pod.Spec.Provider)
		if gerr != nil {
			return fmt.Errorf("lifecycle: %w", gerr)
		}
		switch pod.Status {
		case StatusStopped:
			if err := adapter.Stop(ctx, pod.ID); err != nil {
				return fmt.Errorf("lifecycle: adapter stop: %w", err)
			}
		case StatusRunning:
			// Only call Start when transitioning from Stopped.
			// Destroyed pods cannot be restarted and provisioning pods
			// transition inside Create, not via Start.
			switch prev.Status {
			case StatusStopped:
				if _, err := adapter.Start(ctx, pod.ID); err != nil {
					return fmt.Errorf("lifecycle: adapter start: %w", err)
				}
			case StatusDestroyed:
				return fmt.Errorf("lifecycle: pod %q is destroyed and cannot be started", pod.Name)
			case StatusProvisioning:
				return fmt.Errorf("lifecycle: pod %q is still provisioning", pod.Name)
			}
		case StatusDestroyed:
			// Destroyed transitions go through Delete, not Update.
			// A direct Update to Destroyed bypasses the adapter
			// dispatch on purpose (e.g. Lifecycle.Delete sets the
			// soft-marker after adapter.Destroy succeeded).
		case StatusProvisioning:
			// Pods enter Provisioning only via Create; nothing
			// to dispatch here.
		}
	}
	return r.store.Update(ctx, pod)
}

// Delete dispatches to the adapter for the pod's provider, then
// soft-marks the local row (Status=Destroyed, DestroyedAt=now).
// The row is preserved (not SQL DELETE'd) so historical queries
// keep working — matches existing pod semantics. DestroyOpts may
// be passed via WithDestroyOpts(ctx, opts).
func (r *LifecycleRepository) Delete(ctx context.Context, id string) error {
	pod, err := r.store.Get(ctx, id)
	if err != nil {
		return err
	}
	adapter, err := r.registry.Get(pod.Spec.Provider)
	if err != nil {
		return fmt.Errorf("lifecycle: %w", err)
	}
	opts := destroyOptsFromContext(ctx)
	// The adapter receives only the id; the stored pod's spec
	// overrides ride on ctx so provider-scoped config (gcloud's
	// gcp.project) reaches the teardown. This is the one place
	// that holds the pod before Destroy — kit fixes Delete's
	// signature at (ctx, id) for every caller above.
	ctx = WithPod(ctx, pod)
	if err := adapter.Destroy(ctx, id, opts); err != nil {
		return fmt.Errorf("lifecycle: adapter destroy: %w", err)
	}
	now := time.Now().UTC()
	pod.Status = StatusDestroyed
	pod.Active = false
	pod.UpdatedAt = now
	pod.DestroyedAt = &now
	if err := r.store.Update(ctx, pod); err != nil {
		return fmt.Errorf("lifecycle: mark destroyed: %w", err)
	}
	return nil
}
