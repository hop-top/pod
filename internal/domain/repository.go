package domain

import (
	"context"

	kitdomain "hop.top/kit/go/runtime/domain"
)

// PodRepository extends domain.Repository[Pod] with
// pod-specific query methods.
type PodRepository interface {
	kitdomain.Repository[Pod]
	ListByProvider(ctx context.Context, p PodProvider) ([]Pod, error)
	SetActive(ctx context.Context, id string) error
	GetActive(ctx context.Context) (*Pod, error)
}

// NamerFunc generates a pod name from a spec. The config-naming
// track provides the real implementation; adapters may supply a
// fallback (e.g., counter-based for mock).
type NamerFunc func(PodSpec) (string, error)
