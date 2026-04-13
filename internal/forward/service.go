package forward

import (
	"context"

	"hop.top/pod/internal/domain"
)

// Service manages SSH port-forwarding tunnels.
type Service interface {
	// Forward opens SSH tunnels for the given mappings.
	// Blocks until ctx is cancelled.
	Forward(
		ctx context.Context,
		pod *domain.Pod,
		conn *domain.SSHConfig,
		mappings []PortMapping,
	) error

	// AutoDetect scans the remote pod for known listening
	// services and returns detected ports.
	AutoDetect(
		ctx context.Context,
		pod *domain.Pod,
		conn *domain.SSHConfig,
	) ([]DetectedPort, error)
}
