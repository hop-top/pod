package model

import (
	"context"
	"fmt"
	"strings"

	"hop.top/pod/internal/domain"
)

// List returns all model instances for a pod, probing health
// for each via the connector.
func (s *Service) List(
	ctx context.Context,
	podName string,
	conn domain.Connector,
) ([]ModelInstance, error) {
	instances := s.listForPod(podName)
	for i := range instances {
		status, err := s.probeHealth(
			ctx, &instances[i], conn,
		)
		if err == nil {
			instances[i].Status = status
		}
	}
	return instances, nil
}

// Health probes a single instance's health endpoint.
func (s *Service) Health(
	ctx context.Context,
	instanceID string,
	conn domain.Connector,
) (ModelStatus, error) {
	inst, ok := s.instances[instanceID]
	if !ok {
		return StatusError, ErrInstanceNotFound
	}
	return s.probeHealth(ctx, inst, conn)
}

// probeHealth checks the vLLM /health endpoint via SSH.
func (s *Service) probeHealth(
	ctx context.Context,
	inst *ModelInstance,
	conn domain.Connector,
) (ModelStatus, error) {
	cmd := fmt.Sprintf(
		"curl -sf http://localhost:%d/health", inst.Port,
	)

	stdout, _, err := conn.Exec(ctx, cmd)
	if err != nil {
		return StatusError, nil
	}
	if strings.Contains(stdout, "ok") ||
		strings.Contains(stdout, "healthy") {
		return StatusReady, nil
	}
	return StatusStarting, nil
}
