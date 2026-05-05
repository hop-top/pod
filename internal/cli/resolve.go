package cli

import (
	"context"
	"errors"
	"fmt"

	kitdomain "hop.top/kit/go/runtime/domain"
	"hop.top/pod/internal/domain"
)

// resolvePod looks up a pod by name or falls back to the
// active pod when name is empty.
func resolvePod(
	ctx context.Context,
	repo domain.PodRepository,
	name string,
) (*domain.Pod, error) {
	if name != "" {
		return findByName(ctx, repo, name)
	}

	pod, err := repo.GetActive(ctx)
	if err != nil {
		if errors.Is(err, kitdomain.ErrNotFound) {
			return nil, fmt.Errorf(
				"no active pod; specify a name or run: pod use <name>")
		}
		return nil, err
	}
	return pod, nil
}

// findByName scans pods for a matching name. Returns
// ErrNotFound when no match exists.
func findByName(
	ctx context.Context,
	repo domain.PodRepository,
	name string,
) (*domain.Pod, error) {
	pods, err := repo.List(ctx, kitdomain.Query{})
	if err != nil {
		return nil, err
	}
	for i := range pods {
		if pods[i].Name == name {
			return &pods[i], nil
		}
	}
	return nil, fmt.Errorf(
		"%w: pod %q not found; run: pod ps",
		kitdomain.ErrNotFound, name)
}
