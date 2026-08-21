package daytona

import "testing"

// TestNewIgnoresNilOptions pins the crash that took down every pod
// command the moment a `daytona` binary appeared on PATH.
//
// cmd/pod calls daytona.New(nil) when it discovers the binary, and
// New applied every option without checking, so the nil Option was
// invoked as a function: SIGSEGV before any verb ran. It stayed
// dormant only because the machine had no daytona installed — which
// makes it a crash triggered by an unrelated program existing.
func TestNewIgnoresNilOptions(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("New(nil) panicked: %v", r)
		}
	}()

	a := New(nil)
	if a == nil {
		t.Fatal("New(nil) returned no adapter")
	}
	if a.run == nil {
		t.Error("New(nil) left the adapter with no runner")
	}
}

// TestNewStillAppliesRealOptions keeps the guard from swallowing
// options that are actually there.
func TestNewStillAppliesRealOptions(t *testing.T) {
	r := &fakeRunner{}
	a := New(nil, WithRunner(r), nil)
	if a.run != r {
		t.Error("a real option was dropped alongside the nil ones")
	}
}
