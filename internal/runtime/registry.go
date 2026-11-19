package runtime

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// AutoOrder is the preference order auto-selection walks. Names
// not registered are skipped. host is the last resort.
var AutoOrder = []string{"devvm", "devcontainer", "host"}

// Registry holds runtimes by name.
type Registry struct {
	mu  sync.RWMutex
	rts map[string]Runtime
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{rts: map[string]Runtime{}}
}

// Register adds or replaces a runtime.
func (r *Registry) Register(rt Runtime) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rts[rt.Name()] = rt
}

// Get returns a runtime by name, or an error listing known ones.
func (r *Registry) Get(name string) (Runtime, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rt, ok := r.rts[name]
	if !ok {
		return nil, fmt.Errorf(
			"unknown runtime %q; known runtimes: %s",
			name, strings.Join(r.namesLocked(), ", "))
	}
	return rt, nil
}

// Names lists registered runtime names, sorted.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.namesLocked()
}

func (r *Registry) namesLocked() []string {
	out := make([]string, 0, len(r.rts))
	for n := range r.rts {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

var defaultRegistry = NewRegistry()

// Default is the process-wide registry runtimes self-register
// into from init().
func Default() *Registry { return defaultRegistry }

// Register adds rt to the default registry. Call it from init().
func Register(rt Runtime) { defaultRegistry.Register(rt) }
