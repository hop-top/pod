package domain

import (
	"context"
	"fmt"
	"strings"

	kitdomain "hop.top/kit/go/runtime/domain"
)

// Compile-time check.
var _ kitdomain.Validator[Pod] = (*PodValidator)(nil)

// ValidationError collects multiple field-level violations.
type ValidationError struct {
	Fields []FieldError
}

// FieldError describes a single validation failure.
type FieldError struct {
	Field      string
	Reason     string
	Suggestion string
}

func (e *ValidationError) Error() string {
	msgs := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		msgs[i] = fmt.Sprintf("%s: %s", f.Field, f.Reason)
	}
	return "validation failed: " + strings.Join(msgs, "; ")
}

func (e *ValidationError) Unwrap() error {
	return kitdomain.ErrValidation
}

// PodValidator validates pod specs before persistence.
type PodValidator struct{}

// Validate checks pod invariants. Returns a ValidationError
// wrapping domain.ErrValidation on failure.
func (v *PodValidator) Validate(_ context.Context, p Pod) error {
	var errs []FieldError

	if p.Spec.GPUs.Count < 0 {
		errs = append(errs, FieldError{
			Field:  "spec.gpus.count",
			Reason: "must be >= 0",
		})
	}

	if p.Spec.GPUs.Type != "" && p.Spec.GPUs.Count <= 0 {
		errs = append(errs, FieldError{
			Field:      "spec.gpus.count",
			Reason:     "must be > 0 when GPU type specified",
			Suggestion: "--gpus " + p.Spec.GPUs.Type + ":1",
		})
	}

	if p.Spec.GPUs.Count > 0 && p.Spec.GPUs.Type == "" {
		errs = append(errs, FieldError{
			Field:  "spec.gpus.type",
			Reason: "must be specified when GPU count > 0",
		})
	}

	if len(errs) > 0 {
		return &ValidationError{Fields: errs}
	}
	return nil
}
