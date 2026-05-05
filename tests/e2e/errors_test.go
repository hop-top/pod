//go:build e2e

package e2e

import (
	"context"
	"errors"
	"testing"

	kitdomain "hop.top/kit/go/runtime/domain"

	poddomain "hop.top/pod/internal/domain"
)

func TestE2E_Errors_GPUTypeWithoutCount(t *testing.T) {
	ctx := context.Background()
	comp, _ := bootstrap(t)

	pod := &poddomain.Pod{
		ID:   "err-gpu-type",
		Name: "gpu-type-only",
		Spec: poddomain.PodSpec{
			GPUs: poddomain.GPUSpec{
				Type: "H100", Count: 0,
			},
		},
	}
	err := comp.Service.Create(ctx, pod)
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !errors.Is(err, kitdomain.ErrValidation) {
		t.Errorf(
			"expected ErrValidation, got: %v", err,
		)
	}

	var ve *poddomain.ValidationError
	if errors.As(err, &ve) {
		found := false
		for _, f := range ve.Fields {
			if f.Field == "spec.gpus.count" {
				found = true
			}
		}
		if !found {
			t.Error("expected spec.gpus.count field error")
		}
	}
}

func TestE2E_Errors_NegativeGPUCount(t *testing.T) {
	ctx := context.Background()
	comp, _ := bootstrap(t)

	pod := &poddomain.Pod{
		ID:   "err-neg-gpu",
		Name: "neg-gpu",
		Spec: poddomain.PodSpec{
			GPUs: poddomain.GPUSpec{Count: -1},
		},
	}
	err := comp.Service.Create(ctx, pod)
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !errors.Is(err, kitdomain.ErrValidation) {
		t.Errorf(
			"expected ErrValidation, got: %v", err,
		)
	}
}

func TestE2E_Errors_StopStoppedPod(t *testing.T) {
	ctx := context.Background()
	sm := poddomain.NewPodStateMachine(nil)

	// Transition running -> stopped is valid.
	err := sm.Transition(
		ctx,
		poddomain.StateRunning,
		poddomain.StateStopped,
		false,
	)
	if err != nil {
		t.Fatalf("first stop: %v", err)
	}

	// Transition stopped -> stopped is invalid.
	err = sm.Transition(
		ctx,
		poddomain.StateStopped,
		poddomain.StateStopped,
		false,
	)
	if err == nil {
		t.Fatal("expected ErrInvalidTransition")
	}
	if !errors.Is(err, kitdomain.ErrInvalidTransition) {
		t.Errorf(
			"expected ErrInvalidTransition, got: %v", err,
		)
	}
}

func TestE2E_Errors_GetNotFound(t *testing.T) {
	ctx := context.Background()
	comp, _ := bootstrap(t)

	_, err := comp.Service.Get(ctx, "nonexistent-id")
	if err == nil {
		t.Fatal("expected ErrNotFound")
	}
	if !errors.Is(err, kitdomain.ErrNotFound) {
		t.Errorf(
			"expected ErrNotFound, got: %v", err,
		)
	}
}

func TestE2E_Errors_DestroyedPodCannotRestart(t *testing.T) {
	ctx := context.Background()
	sm := poddomain.NewPodStateMachine(nil)

	// Destroyed has no valid transitions.
	err := sm.Transition(
		ctx,
		poddomain.StateDestroyed,
		poddomain.StateRunning,
		false,
	)
	if err == nil {
		t.Fatal("expected ErrInvalidTransition")
	}
	if !errors.Is(err, kitdomain.ErrInvalidTransition) {
		t.Errorf(
			"expected ErrInvalidTransition, got: %v", err,
		)
	}
}

func TestE2E_Errors_GPUCountWithoutType(t *testing.T) {
	ctx := context.Background()
	comp, _ := bootstrap(t)

	pod := &poddomain.Pod{
		ID:   "err-count-notype",
		Name: "count-notype",
		Spec: poddomain.PodSpec{
			GPUs: poddomain.GPUSpec{
				Type: "", Count: 2,
			},
		},
	}
	err := comp.Service.Create(ctx, pod)
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !errors.Is(err, kitdomain.ErrValidation) {
		t.Errorf(
			"expected ErrValidation, got: %v", err,
		)
	}
}

func TestE2E_Errors_SetActiveNonexistent(t *testing.T) {
	ctx := context.Background()
	comp, _ := bootstrap(t)

	err := comp.Repo.SetActive(ctx, "does-not-exist")
	if err == nil {
		t.Fatal("expected ErrNotFound")
	}
	if !errors.Is(err, kitdomain.ErrNotFound) {
		t.Errorf(
			"expected ErrNotFound, got: %v", err,
		)
	}
}

func TestE2E_Errors_GetActiveWhenNoneSet(t *testing.T) {
	ctx := context.Background()
	comp, _ := bootstrap(t)

	_, err := comp.Repo.GetActive(ctx)
	if err == nil {
		t.Fatal("expected ErrNotFound")
	}
	if !errors.Is(err, kitdomain.ErrNotFound) {
		t.Errorf(
			"expected ErrNotFound, got: %v", err,
		)
	}
}
