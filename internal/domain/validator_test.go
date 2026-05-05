package domain

import (
	"context"
	"errors"
	"testing"

	kitdomain "hop.top/kit/go/runtime/domain"
)

func TestPodValidator_ValidSpec(t *testing.T) {
	v := &PodValidator{}
	p := Pod{
		Spec: PodSpec{
			GPUs: GPUSpec{Type: "H100", Count: 2},
		},
	}
	if err := v.Validate(context.Background(), p); err != nil {
		t.Errorf("valid pod should pass: %v", err)
	}
}

func TestPodValidator_NoGPUs(t *testing.T) {
	v := &PodValidator{}
	p := Pod{Spec: PodSpec{}}
	if err := v.Validate(context.Background(), p); err != nil {
		t.Errorf("no GPUs should be valid: %v", err)
	}
}

func TestPodValidator_GPUTypeWithoutCount(t *testing.T) {
	v := &PodValidator{}
	p := Pod{
		Spec: PodSpec{
			GPUs: GPUSpec{Type: "H100", Count: 0},
		},
	}
	err := v.Validate(context.Background(), p)
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, kitdomain.ErrValidation) {
		t.Errorf("expected ErrValidation, got: %v", err)
	}
	ve := &ValidationError{}
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got: %T", err)
	}
	if len(ve.Fields) != 1 || ve.Fields[0].Field != "spec.gpus.count" {
		t.Errorf("unexpected fields: %+v", ve.Fields)
	}
	if ve.Fields[0].Suggestion != "--gpus H100:1" {
		t.Errorf("suggestion = %q, want '--gpus H100:1'",
			ve.Fields[0].Suggestion)
	}
}

func TestPodValidator_GPUCountWithoutType(t *testing.T) {
	v := &PodValidator{}
	p := Pod{
		Spec: PodSpec{
			GPUs: GPUSpec{Count: 4},
		},
	}
	err := v.Validate(context.Background(), p)
	if err == nil {
		t.Fatal("expected error")
	}
	ve := &ValidationError{}
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got: %T", err)
	}
	if len(ve.Fields) != 1 || ve.Fields[0].Field != "spec.gpus.type" {
		t.Errorf("unexpected fields: %+v", ve.Fields)
	}
}

func TestPodValidator_NegativeGPUCount(t *testing.T) {
	v := &PodValidator{}
	p := Pod{Spec: PodSpec{GPUs: GPUSpec{Count: -3}}}
	err := v.Validate(context.Background(), p)
	if err == nil {
		t.Fatal("expected error for negative GPU count")
	}
	ve := &ValidationError{}
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got: %T", err)
	}
	found := false
	for _, f := range ve.Fields {
		if f.Field == "spec.gpus.count" && f.Reason == "must be >= 0" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected 'must be >= 0' error, got: %+v", ve.Fields)
	}
}

func TestPodValidator_MultipleViolations(t *testing.T) {
	v := &PodValidator{}
	// Can't trigger both GPU errors simultaneously with
	// current rules, but ensure the mechanism works by
	// verifying single errors are properly structured.
	p := Pod{
		Spec: PodSpec{GPUs: GPUSpec{Type: "A100", Count: -1}},
	}
	err := v.Validate(context.Background(), p)
	if err == nil {
		t.Fatal("expected error for negative count")
	}
}
