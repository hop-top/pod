package model

import (
	"context"
	"errors"
	"fmt"

	"hop.top/pod/internal/domain"
)

// ErrInstanceNotFound is returned when an instance ID does
// not exist in the service's state.
var ErrInstanceNotFound = errors.New("model instance not found")

// Stop terminates a specific model instance on the pod.
func (s *Service) Stop(
	ctx context.Context,
	instanceID string,
	conn domain.Connector,
) error {
	inst, ok := s.instances[instanceID]
	if !ok {
		return ErrInstanceNotFound
	}
	return s.stopInstance(ctx, inst, conn)
}

// StopAll terminates all model instances on a pod.
func (s *Service) StopAll(
	ctx context.Context,
	podName string,
	conn domain.Connector,
) error {
	var errs []error
	for _, inst := range s.instances {
		if inst.PodName != podName {
			continue
		}
		if err := s.stopInstance(ctx, inst, conn); err != nil {
			errs = append(errs, fmt.Errorf(
				"stop %s: %w", inst.ID, err,
			))
		}
	}
	return errors.Join(errs...)
}

// stopInstance sends SIGTERM to the vLLM process and cleans
// up local state.
func (s *Service) stopInstance(
	ctx context.Context,
	inst *ModelInstance,
	conn domain.Connector,
) error {
	if inst.PID > 0 {
		cmd := fmt.Sprintf("kill %d 2>/dev/null", inst.PID)
		_, _, _ = conn.Exec(ctx, cmd)
	}

	inst.Status = StatusStopped
	s.ports.Free(inst.Port)

	return nil
}

// RemoveInstance removes a stopped instance from state.
func (s *Service) RemoveInstance(instanceID string) {
	delete(s.instances, instanceID)
}

// Instances returns a snapshot of all tracked instances.
func (s *Service) Instances() map[string]ModelInstance {
	out := make(map[string]ModelInstance, len(s.instances))
	for k, v := range s.instances {
		out[k] = *v
	}
	return out
}
