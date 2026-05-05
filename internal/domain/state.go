package domain

import "hop.top/kit/go/runtime/domain"

// Pod lifecycle states as domain.State values.
var (
	StateProvisioning = domain.State("provisioning")
	StateRunning      = domain.State("running")
	StateStopped      = domain.State("stopped")
	StateDestroyed    = domain.State("destroyed")
)

// PodTransitionRules defines valid pod state transitions.
var PodTransitionRules = map[domain.State][]domain.State{
	StateProvisioning: {StateRunning},
	StateRunning:      {StateStopped, StateDestroyed},
	StateStopped:      {StateRunning, StateDestroyed},
	StateDestroyed:    {},
}

// NewPodStateMachine creates a StateMachine configured with
// pod lifecycle transition rules.
func NewPodStateMachine(pub domain.EventPublisher) *domain.StateMachine {
	return domain.NewStateMachine(PodTransitionRules, pub)
}

// StatusToState converts PodStatus to domain.State.
func StatusToState(s PodStatus) domain.State {
	return domain.State(s.String())
}

// StateToStatus converts domain.State to PodStatus.
func StateToStatus(s domain.State) (PodStatus, error) {
	return ParsePodStatus(string(s))
}
