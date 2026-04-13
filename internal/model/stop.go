package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrInstanceNotFound is returned when an instance ID does
// not exist in the service's state.
var ErrInstanceNotFound = errors.New(
	"model instance not found",
)

// Stop terminates a specific model instance on the pod.
func (s *Service) Stop(
	ctx context.Context,
	instanceID string,
) error {
	inst, ok := s.instances[instanceID]
	if !ok {
		return ErrInstanceNotFound
	}
	return s.stopInstance(ctx, inst)
}

// StopAll terminates all model instances on a pod.
func (s *Service) StopAll(
	ctx context.Context,
	podName string,
) error {
	var errs []error
	for _, inst := range s.instances {
		if inst.PodName != podName {
			continue
		}
		if err := s.stopInstance(ctx, inst); err != nil {
			errs = append(errs, fmt.Errorf(
				"stop %s: %w", inst.ID, err,
			))
		}
	}
	return errors.Join(errs...)
}

// stopInstance sends SIGTERM to the vLLM process and cleans
// up local state only after confirming the process is gone.
func (s *Service) stopInstance(
	ctx context.Context,
	inst *ModelInstance,
) error {
	if inst.PID > 0 {
		killCmd := fmt.Sprintf(
			"kill %d", inst.PID,
		)
		_, stderr, err := s.conn.Exec(ctx, killCmd)
		if err != nil {
			return fmt.Errorf(
				"kill PID %d: %w (stderr: %s)",
				inst.PID, err, stderr,
			)
		}

		// Verify process is gone.
		checkCmd := fmt.Sprintf(
			"kill -0 %d 2>/dev/null; echo $?",
			inst.PID,
		)
		stdout, _, _ := s.conn.Exec(ctx, checkCmd)
		if strings.TrimSpace(stdout) == "0" {
			return fmt.Errorf(
				"PID %d still alive after kill",
				inst.PID,
			)
		}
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
	out := make(
		map[string]ModelInstance, len(s.instances),
	)
	for k, v := range s.instances {
		out[k] = *v
	}
	return out
}
