package model

import (
	"context"
	"io"
)

// ModelService manages vLLM model instances on pods.
type ModelService interface {
	// Serve deploys a model on the active pod.
	Serve(ctx context.Context, modelID string, opts ServeOpts) (
		*ModelInstance, error,
	)

	// List returns all model instances for a pod.
	List(ctx context.Context, podName string) (
		[]ModelInstance, error,
	)

	// Logs returns a reader for model process output.
	Logs(ctx context.Context, instanceID string, follow bool) (
		io.Reader, error,
	)

	// Stop terminates a specific model instance.
	Stop(ctx context.Context, instanceID string) error

	// StopAll terminates all models on a pod.
	StopAll(ctx context.Context, podName string) error

	// Health probes a model instance's health endpoint.
	Health(ctx context.Context, instanceID string) (
		ModelStatus, error,
	)
}
