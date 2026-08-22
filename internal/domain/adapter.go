package domain

import "context"

// Adapter handles remote lifecycle operations on a compute
// backend. Repository handles local state; Adapter handles
// remote ops. PodService orchestrates both.
type Adapter interface {
	// Create provisions a new pod on the remote backend.
	Create(ctx context.Context, spec PodSpec) (*Pod, Connector, error)

	// Destroy tears down a pod on the remote backend.
	Destroy(ctx context.Context, id string, opts DestroyOpts) error

	// Start resumes a stopped pod. No-op adapters return nil.
	Start(ctx context.Context, id string) (Connector, error)

	// Stop pauses a running pod. Advisory adapters return nil.
	Stop(ctx context.Context, id string) error

	// Connect returns a Connector for an existing pod.
	Connect(ctx context.Context, id string) (Connector, error)

	// Provider returns this adapter's provider type.
	Provider() PodProvider
}

// overridesKey carries a pod's Spec.Overrides through mutation
// verbs via context. Destroy, Start, and Stop receive only the
// instance id — Destroy's shape is further fixed upstream by
// kit's Service.Delete (ctx, id) — so per-pod provider config
// rides on ctx, following the WithDestroyOpts precedent in
// lifecycle_repo.go.
type overridesKey struct{}

// WithOverrides attaches a pod's spec overrides to ctx for
// adapters to read during mutations. Callers that hold the pod
// (CLI verbs, LifecycleRepository.Delete) wrap ctx before
// dispatching to the adapter.
func WithOverrides(
	ctx context.Context,
	overrides map[string]any,
) context.Context {
	return context.WithValue(ctx, overridesKey{}, overrides)
}

// OverridesFromContext extracts spec overrides from ctx, nil when
// absent. Adapters treat a missing map (or key) as "use ambient
// provider defaults" — the same fallback Create applies when the
// spec itself omits the override.
func OverridesFromContext(ctx context.Context) map[string]any {
	if v, ok := ctx.Value(overridesKey{}).(map[string]any); ok {
		return v
	}
	return nil
}
