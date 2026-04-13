package model

import (
	"context"
	"io"

	"hop.top/pod/internal/domain"
)

// ModelService manages vLLM model instances on pods.
type ModelService interface {
	// Serve deploys a model on the active pod.
	Serve(
		ctx context.Context,
		modelID string,
		opts ServeOpts,
	) (*ModelInstance, error)

	// List returns all model instances for a pod.
	List(ctx context.Context, podName string) (
		[]ModelInstance, error,
	)

	// Logs returns a reader for model process output.
	Logs(
		ctx context.Context,
		instanceID string,
		follow bool,
	) (io.Reader, error)

	// Stop terminates a specific model instance.
	Stop(ctx context.Context, instanceID string) error

	// StopAll terminates all models on a pod.
	StopAll(ctx context.Context, podName string) error

	// Health probes a model instance's health endpoint.
	Health(ctx context.Context, instanceID string) (
		ModelStatus, error,
	)
}

// Compile-time check: Service implements ModelService.
var _ ModelService = (*Service)(nil)

// Service implements ModelService by wrapping a Connector
// for remote command execution.
type Service struct {
	conn      domain.Connector
	pod       *domain.Pod
	registry  *ModelRegistry
	ports     *PortAllocator
	instances map[string]*ModelInstance // keyed by instance ID
}

// NewService creates a new model service with the given
// connector and pod.
func NewService(
	registry *ModelRegistry,
	conn domain.Connector,
	pod *domain.Pod,
) *Service {
	return &Service{
		conn:      conn,
		pod:       pod,
		registry:  registry,
		ports:     NewPortAllocator(),
		instances: make(map[string]*ModelInstance),
	}
}
