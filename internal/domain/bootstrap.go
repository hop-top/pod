package domain

import (
	kitdomain "hop.top/kit/go/runtime/domain"
)

// Components holds the wired domain layer, ready for CLI
// or HTTP consumption.
type Components struct {
	Registry *Registry
	Repo     PodRepository
	Service  *kitdomain.Service[Pod]
	SM       *kitdomain.StateMachine
}

// Bootstrap wires the domain layer: opens store, registers
// adapters, builds the lifecycle dispatch repository, and wraps
// it in a kit/domain.Service[Pod] so pre_validated and
// pre_persisted seams fire BEFORE any cloud API call.
//
// The Service's Repository is LifecycleRepository (adapter
// dispatch + local persistence), NOT the raw SQLite repo.
// Components.Repo still exposes the SQLite-backed
// PodRepository for query paths (ListByProvider, GetActive,
// SetActive) that don't need adapter dispatch.
func Bootstrap(
	dbPath string,
	pub kitdomain.EventPublisher,
	adapters ...Adapter,
) (*Components, error) {
	store, err := OpenPodStore(dbPath)
	if err != nil {
		return nil, err
	}

	reg := NewRegistry()
	for _, a := range adapters {
		reg.Register(a)
	}

	sm := NewPodStateMachine(pub)
	validator := &PodValidator{}
	lifecycle := NewLifecycleRepository(store, reg)

	var opts []kitdomain.Option[Pod]
	if pub != nil {
		opts = append(opts, kitdomain.WithPublisher[Pod](pub))
	}
	opts = append(opts, kitdomain.WithValidation[Pod](validator))

	svc := kitdomain.NewService[Pod](lifecycle, opts...)

	return &Components{
		Registry: reg,
		Repo:     store,
		Service:  svc,
		SM:       sm,
	}, nil
}
