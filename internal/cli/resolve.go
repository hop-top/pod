package cli

import (
	"context"
	"errors"
	"fmt"

	"hop.top/kit/go/console/output"
	kitdomain "hop.top/kit/go/runtime/domain"
	"hop.top/pod/internal/computeruse"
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

// resolvedConnector bundles a live transport with the pod it
// belongs to, so callers never have to re-resolve the pod to
// name it in output.
//
// Conn.SSHConfig() MAY be nil: not every adapter is SSH-capable
// (the mock adapter never is, and the docker adapter forwards
// without one). Callers that need a tunnel MUST gate on
// CanTunnel rather than dereferencing SSHConfig; callers that
// need SSH itself — `pod ssh`, the read-only tmux attach — check
// SSHConfig, which is the narrower question.
type resolvedConnector struct {
	Pod  *domain.Pod
	Conn domain.Connector
}

// CanTunnel reports whether the connector can carry a port
// forward to the local machine.
//
// It delegates to computeruse.CanTunnel rather than restating the
// rule, so the CLI gate and the tunnel-opening gate cannot
// disagree about the same connector.
func (r resolvedConnector) CanTunnel() bool {
	return computeruse.CanTunnel(r.Conn)
}

// resolveConnector resolves a pod by name (or the active pod
// when name is empty) and opens a transport to it via the pod's
// registered adapter. Every failure path is a structured
// envelope echoing the failing input.
func resolveConnector(
	ctx context.Context,
	comp *domain.Components,
	name string,
) (resolvedConnector, error) {
	pod, err := resolvePod(ctx, comp.Repo, name)
	if err != nil {
		return resolvedConnector{}, err
	}

	adapter, err := comp.Registry.Get(pod.Spec.Provider)
	if err != nil {
		return resolvedConnector{}, &output.Error{
			Code: output.CodeNotFound,
			Message: fmt.Sprintf(
				"no adapter registered for provider %q (pod %q)",
				pod.Spec.Provider, pod.Name),
			SuggestedFix: "run `pod adapter list` to see available adapters",
			ExitCode:     3,
		}
	}

	conn, err := adapter.Connect(domain.WithPod(ctx, pod), pod.ID)
	if err != nil {
		if errors.Is(err, kitdomain.ErrNotFound) {
			return resolvedConnector{}, &output.Error{
				Code: output.CodeNotFound,
				Message: fmt.Sprintf(
					"pod %q is unknown to the %q adapter",
					pod.Name, pod.Spec.Provider),
				SuggestedFix: "run `pod ps` to refresh local state, then recreate the pod",
				ExitCode:     3,
			}
		}
		return resolvedConnector{}, &output.Error{
			Code: output.CodeGeneric,
			Message: fmt.Sprintf(
				"connect to pod %q: %v", pod.Name, err),
			SuggestedFix: "check the pod is running with `pod ps`, then retry",
			ExitCode:     1,
		}
	}
	if conn == nil {
		return resolvedConnector{}, &output.Error{
			Code: output.CodeGeneric,
			Message: fmt.Sprintf(
				"adapter %q returned no connector for pod %q",
				pod.Spec.Provider, pod.Name),
			SuggestedFix: "run `pod start " + pod.Name + "` to bring the pod up, then retry",
			ExitCode:     1,
		}
	}

	return resolvedConnector{Pod: pod, Conn: conn}, nil
}
