package cli

import (
	"context"

	"hop.top/pod/internal/computeruse"
)

// StartOnDisplay runs a process on a pod's display, resolving the pod
// and its transport the same way every other verb does.
//
// This is the composition seam for the showcase runner: it has to start
// a browser on the pod's framebuffer and, later, an assistant process,
// and both are the same three steps — resolve, probe the stack, exec
// detached. It is deliberately an internal API rather than a `pod
// launch` tool: nothing here is user-facing, so it adds no top-level
// verb (ADR-014's budget is full at 11/11) and no registry entry whose
// only job would be to turn argv back into a ProcessSpec.
//
// The refusal envelopes come from computeruse and reach the user
// unchanged, so a pod with no capability and a pod with no live stack
// stay distinguishable here exactly as they are under
// `pod launch viewer`.
func (a *App) StartOnDisplay(
	ctx context.Context,
	podName string,
	spec computeruse.ProcessSpec,
) (computeruse.PodProcess, error) {
	r, err := resolveConnector(ctx, a.Comp, podName)
	if err != nil {
		return computeruse.PodProcess{}, err
	}
	runner := &computeruse.DisplayRunner{
		Stack: computeruse.ConnectorProbe{},
	}
	return runner.Start(ctx, r.Pod, r.Conn, spec)
}
