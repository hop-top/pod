package domain

import (
	kitdomain "hop.top/kit/domain"
)

// Components holds the wired domain layer, ready for CLI
// or HTTP consumption.
type Components struct {
	Registry *Registry
	Repo     PodRepository
	Service  *kitdomain.Service[Pod]
	SM       *kitdomain.StateMachine
}

// Bootstrap wires the domain layer: opens store, creates
// service with middleware, registers adapters.
func Bootstrap(
	dbPath string,
	pub kitdomain.EventPublisher,
	adapters ...Adapter,
) (*Components, error) {
	repo, err := OpenPodStore(dbPath)
	if err != nil {
		return nil, err
	}

	sm := NewPodStateMachine(pub)
	validator := &PodValidator{}

	var opts []kitdomain.Option[Pod]
	if pub != nil {
		opts = append(opts, kitdomain.WithPublisher[Pod](pub))
	}
	opts = append(opts, kitdomain.WithValidation[Pod](validator))

	svc := kitdomain.NewService[Pod](repo, opts...)

	reg := NewRegistry()
	for _, a := range adapters {
		reg.Register(a)
	}

	return &Components{
		Registry: reg,
		Repo:     repo,
		Service:  svc,
		SM:       sm,
	}, nil
}
