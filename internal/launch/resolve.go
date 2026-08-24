package launch

import (
	"context"
	"fmt"
	"strings"

	kitdomain "hop.top/kit/go/runtime/domain"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/model"
)

// Resolver locates the target pod and model for a launch.
type Resolver struct {
	Repo     domain.PodRepository
	ModelSvc ModelLister
}

// ModelLister is the subset of model.ModelService needed
// for target resolution.
type ModelLister interface {
	List(ctx context.Context, podName string) (
		[]model.ModelInstance, error,
	)
}

// Resolve finds the pod and model to target based on user
// inputs. Priority:
//  1. Explicit --pod → use it directly
//  2. Explicit --model → scan all pods for a match
//  3. Neither → active pod + sole running model
func (r *Resolver) Resolve(
	ctx context.Context,
	podName, modelName string,
) (*ResolvedTarget, error) {
	switch {
	case podName != "":
		return r.resolveByPod(ctx, podName, modelName)
	case modelName != "":
		return r.resolveByModel(ctx, modelName)
	default:
		return r.resolveDefault(ctx)
	}
}

func (r *Resolver) resolveByPod(
	ctx context.Context,
	podName, modelName string,
) (*ResolvedTarget, error) {
	pod, err := r.findPod(ctx, podName)
	if err != nil {
		return nil, err
	}

	if modelName == "" {
		return &ResolvedTarget{
			PodName: pod.Name,
			PodID:   pod.ID,
		}, nil
	}

	inst, err := r.findModel(ctx, pod.Name, modelName)
	if err != nil {
		return nil, err
	}

	return &ResolvedTarget{
		PodName: pod.Name,
		PodID:   pod.ID,
		ModelID: inst.ModelID,
		Port:    inst.Port,
		APIKey:  inst.APIKey,
	}, nil
}

func (r *Resolver) resolveByModel(
	ctx context.Context,
	modelName string,
) (*ResolvedTarget, error) {
	pods, err := r.Repo.List(ctx, kitdomain.Query{})
	if err != nil {
		return nil, fmt.Errorf("list pods: %w", err)
	}

	var matches []ResolvedTarget
	var scanErrs []string
	for _, pod := range pods {
		if pod.Status != domain.StatusRunning {
			continue
		}
		instances, err := r.ModelSvc.List(ctx, pod.Name)
		if err != nil {
			scanErrs = append(scanErrs,
				fmt.Sprintf("%s: %v", pod.Name, err),
			)
			continue
		}
		for _, inst := range instances {
			if inst.ModelID == modelName &&
				inst.Status == model.StatusReady {
				matches = append(matches, ResolvedTarget{
					PodName: pod.Name,
					PodID:   pod.ID,
					ModelID: inst.ModelID,
					Port:    inst.Port,
					APIKey:  inst.APIKey,
				})
			}
		}
	}

	switch len(matches) {
	case 0:
		if len(scanErrs) > 0 {
			return nil, fmt.Errorf(
				"model %q not found; "+
					"failed to scan pods: %s",
				modelName,
				strings.Join(scanErrs, "; "),
			)
		}
		return nil, fmt.Errorf(
			"model %q not found on any running pod",
			modelName,
		)
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf(
			"model %q found on %d pods; "+
				"use --pod to disambiguate",
			modelName, len(matches),
		)
	}
}

func (r *Resolver) resolveDefault(
	ctx context.Context,
) (*ResolvedTarget, error) {
	pod, err := r.Repo.GetActive(ctx)
	if err != nil {
		return nil, fmt.Errorf(
			"no active pod; use --pod or --model: %w",
			err,
		)
	}

	instances, err := r.ModelSvc.List(ctx, pod.Name)
	if err != nil {
		return nil, fmt.Errorf(
			"list models on %s: %w", pod.Name, err,
		)
	}

	var ready []model.ModelInstance
	for _, inst := range instances {
		if inst.Status == model.StatusReady {
			ready = append(ready, inst)
		}
	}

	switch len(ready) {
	case 0:
		return &ResolvedTarget{
			PodName: pod.Name,
			PodID:   pod.ID,
		}, nil
	case 1:
		return &ResolvedTarget{
			PodName: pod.Name,
			PodID:   pod.ID,
			ModelID: ready[0].ModelID,
			Port:    ready[0].Port,
			APIKey:  ready[0].APIKey,
		}, nil
	default:
		return nil, fmt.Errorf(
			"%d models running on %s; "+
				"use --model to pick one",
			len(ready), pod.Name,
		)
	}
}

func (r *Resolver) findPod(
	ctx context.Context,
	name string,
) (*domain.Pod, error) {
	pods, err := r.Repo.List(ctx, kitdomain.Query{})
	if err != nil {
		return nil, fmt.Errorf("list pods: %w", err)
	}
	for i := range pods {
		if pods[i].Name == name {
			return &pods[i], nil
		}
	}
	return nil, fmt.Errorf("pod %q not found", name)
}

func (r *Resolver) findModel(
	ctx context.Context,
	podName, modelName string,
) (*model.ModelInstance, error) {
	instances, err := r.ModelSvc.List(ctx, podName)
	if err != nil {
		return nil, fmt.Errorf(
			"list models on %s: %w", podName, err,
		)
	}
	var found bool
	for i := range instances {
		if instances[i].ModelID == modelName {
			found = true
			if instances[i].Status == model.StatusReady {
				return &instances[i], nil
			}
		}
	}
	if found {
		return nil, fmt.Errorf(
			"model %q on pod %s exists but is not ready",
			modelName, podName,
		)
	}
	return nil, fmt.Errorf(
		"model %q not found on pod %s",
		modelName, podName,
	)
}
