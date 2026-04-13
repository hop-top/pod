package domain

import (
	"context"
	"fmt"
)

// State is a string label for entity states (e.g. "open", "closed").
type State string

// StateMachine enforces allowed state transitions and optionally publishes
// events for pre/post transition hooks via an EventPublisher.
type StateMachine struct {
	rules map[State][]State
	pub   EventPublisher
}

// NewStateMachine creates a state machine with the given transition rules.
// The publisher parameter is optional (nil disables event hooks).
func NewStateMachine(rules map[State][]State, pub EventPublisher) *StateMachine {
	return &StateMachine{rules: rules, pub: pub}
}

// TransitionPayload is the event payload for state transitions.
type TransitionPayload struct {
	From  State
	To    State
	Force bool
}

// Transition validates and executes a state change from → to.
//
// When force is true the rules check is skipped.
//
// If an EventPublisher is configured:
//   - A synchronous "domain.state.pre-transition" event is published first;
//     any subscriber returning an error vetoes the transition.
//   - A best-effort "domain.state.post-transition" event fires in a goroutine
//     after success (non-blocking fire-and-forget).
func (sm *StateMachine) Transition(ctx context.Context, from, to State, force bool) error {
	if !force {
		allowed, ok := sm.rules[from]
		if !ok {
			return fmt.Errorf("%w: no rules for state %q", ErrInvalidTransition, from)
		}
		found := false
		for _, s := range allowed {
			if s == to {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: %q → %q", ErrInvalidTransition, from, to)
		}
	}

	payload := TransitionPayload{From: from, To: to, Force: force}

	// Pre-transition: sync event (veto-able).
	if sm.pub != nil {
		if err := sm.pub.Publish(ctx, "domain.state.pre-transition", "domain.statemachine", payload); err != nil {
			return fmt.Errorf("pre-transition veto: %w", err)
		}
	}

	// Post-transition: fire-and-forget in a goroutine.
	if sm.pub != nil {
		go func() {
			_ = sm.pub.Publish(ctx, "domain.state.post-transition", "domain.statemachine", payload)
		}()
	}

	return nil
}
