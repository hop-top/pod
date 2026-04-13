package domain

import (
	"fmt"
	"sort"
	"strings"
)

// Registry maps providers to their adapter implementations.
type Registry struct {
	adapters map[PodProvider]Adapter
}

// NewRegistry creates an empty adapter registry.
func NewRegistry() *Registry {
	return &Registry{adapters: make(map[PodProvider]Adapter)}
}

// Register adds an adapter for the given provider.
func (r *Registry) Register(a Adapter) {
	if r.adapters == nil {
		r.adapters = make(map[PodProvider]Adapter)
	}
	r.adapters[a.Provider()] = a
}

// Get returns the adapter for a provider. Returns an error
// listing available providers if not found.
func (r *Registry) Get(p PodProvider) (Adapter, error) {
	a, ok := r.adapters[p]
	if !ok {
		return nil, fmt.Errorf(
			"no adapter for provider %q (available: %s)",
			p, r.available(),
		)
	}
	return a, nil
}

// Default returns the sole registered adapter, or an error
// if zero or multiple adapters are registered.
func (r *Registry) Default() (Adapter, error) {
	if len(r.adapters) == 0 {
		return nil, fmt.Errorf("no adapters registered")
	}
	if len(r.adapters) == 1 {
		for _, a := range r.adapters {
			return a, nil
		}
	}
	return nil, fmt.Errorf(
		"multiple adapters registered, specify --provider (available: %s)",
		r.available(),
	)
}

// MustGet panics if the provider is not registered. Test helper.
func (r *Registry) MustGet(p PodProvider) Adapter {
	a, err := r.Get(p)
	if err != nil {
		panic(err)
	}
	return a
}

func (r *Registry) available() string {
	names := make([]string, 0, len(r.adapters))
	for p := range r.adapters {
		names = append(names, p.String())
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}
