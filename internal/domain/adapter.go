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
