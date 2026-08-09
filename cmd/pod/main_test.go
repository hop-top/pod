package main

import (
	"errors"
	"testing"

	"hop.top/kit/go/console/output"
)

func TestExitCodeFromEnvelope(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"usage", output.UsageError("bad flag"), 2},
		{"not found", output.NotFoundError("nope"), 3},
		{"conflict", output.ConflictError("exists"), 4},
		{"wrapped envelope", errors.Join(errors.New("outer"), output.NotFoundError("inner")), 3},
		{"bare error", errors.New("plain"), 0},
		{"nil", nil, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := exitCodeFromEnvelope(tc.err); got != tc.want {
				t.Fatalf("exitCodeFromEnvelope(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}
