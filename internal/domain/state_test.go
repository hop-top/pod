package domain

import (
	"context"
	"errors"
	"testing"

	kitdomain "hop.top/kit/go/runtime/domain"
)

func TestPodStateMachine_ValidTransitions(t *testing.T) {
	sm := NewPodStateMachine(nil)
	ctx := context.Background()

	valid := []struct {
		from, to kitdomain.State
	}{
		{StateProvisioning, StateRunning},
		{StateRunning, StateStopped},
		{StateStopped, StateRunning},
		{StateRunning, StateDestroyed},
		{StateStopped, StateDestroyed},
	}
	for _, tt := range valid {
		t.Run(string(tt.from)+"→"+string(tt.to), func(t *testing.T) {
			if err := sm.Transition(ctx, tt.from, tt.to, false); err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestPodStateMachine_InvalidTransitions(t *testing.T) {
	sm := NewPodStateMachine(nil)
	ctx := context.Background()

	invalid := []struct {
		from, to kitdomain.State
	}{
		{StateProvisioning, StateStopped},
		{StateProvisioning, StateDestroyed},
		{StateStopped, StateProvisioning},
		{StateRunning, StateProvisioning},
		{StateDestroyed, StateRunning},
		{StateDestroyed, StateStopped},
	}
	for _, tt := range invalid {
		t.Run(string(tt.from)+"→"+string(tt.to), func(t *testing.T) {
			err := sm.Transition(ctx, tt.from, tt.to, false)
			if err == nil {
				t.Error("expected error for invalid transition")
			}
			if !errors.Is(err, kitdomain.ErrInvalidTransition) {
				t.Errorf("expected ErrInvalidTransition, got: %v", err)
			}
		})
	}
}

func TestPodStateMachine_ForceBypass(t *testing.T) {
	sm := NewPodStateMachine(nil)
	ctx := context.Background()

	// Normally invalid: destroyed → running
	err := sm.Transition(ctx, StateDestroyed, StateRunning, true)
	if err != nil {
		t.Errorf("force should bypass rules, got: %v", err)
	}
}

func TestStatusToState_RoundTrip(t *testing.T) {
	for _, s := range []PodStatus{
		StatusProvisioning, StatusRunning,
		StatusStopped, StatusDestroyed,
	} {
		state := StatusToState(s)
		got, err := StateToStatus(state)
		if err != nil {
			t.Errorf("StateToStatus(%q) error: %v", state, err)
		}
		if got != s {
			t.Errorf("round-trip failed: %v → %q → %v", s, state, got)
		}
	}
}
