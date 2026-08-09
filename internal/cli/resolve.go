package cli

import (
	"context"
	"errors"
	"fmt"

	"hop.top/kit/go/console/output"
	kitdomain "hop.top/kit/go/runtime/domain"
	"hop.top/pod/internal/domain"
)

// resolvePod looks up a pod by name or falls back to the
// active pod when name is empty. Failures are structured
// NOT_FOUND envelopes (exit 3) carrying corrective guidance.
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
			return nil, &output.Error{
				Code:         output.CodeNotFound,
				Message:      "no active pod set",
				SuggestedFix: "specify a pod name, or run `pod use <name>` to set the active pod",
				ExitCode:     3,
			}
		}
		return nil, err
	}
	return pod, nil
}

// findByName scans pods for a matching name. Returns a structured
// NOT_FOUND envelope echoing the failing input when no match exists.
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
	return nil, &output.Error{
		Code:         output.CodeNotFound,
		Message:      fmt.Sprintf("pod %q not found", name),
		SuggestedFix: "run `pod ps` to list known pods",
		ExitCode:     3,
	}
}
