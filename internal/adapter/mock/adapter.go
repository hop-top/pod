package mock

import (
	"context"
	"fmt"
	"sync"
	"time"

	"hop.top/kit/domain"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Adapter = (*Adapter)(nil)

// Adapter is an in-memory adapter for testing and demos.
type Adapter struct {
	mu     sync.RWMutex
	pods   map[string]*poddomain.Pod
	seq    int
	namer  poddomain.NamerFunc
	sm     *domain.StateMachine
}

// New creates a mock adapter. namer may be nil (counter-based
// fallback). sm may be nil (no transition validation).
func New(namer poddomain.NamerFunc, sm *domain.StateMachine) *Adapter {
	return &Adapter{
		pods:  make(map[string]*poddomain.Pod),
		namer: namer,
		sm:    sm,
	}
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderMock
}

func (a *Adapter) Create(ctx context.Context, spec poddomain.PodSpec) (*poddomain.Pod, poddomain.Connector, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.seq++
	id := fmt.Sprintf("mock-%d", a.seq)

	name := spec.Name
	if name == "" && a.namer != nil {
		var err error
		name, err = a.namer(spec)
		if err != nil {
			return nil, nil, fmt.Errorf("namer: %w", err)
		}
	}
	if name == "" {
		name = id
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        id,
		Name:      name,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		CreatedAt: now,
		UpdatedAt: now,
	}

	a.pods[id] = pod
	return pod, &mockConnector{}, nil
}

func (a *Adapter) Destroy(_ context.Context, id string, _ poddomain.DestroyOpts) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	pod, ok := a.pods[id]
	if !ok {
		return domain.ErrNotFound
	}

	if a.sm != nil {
		from := poddomain.StatusToState(pod.Status)
		to := poddomain.StateDestroyed
		if err := a.sm.Transition(context.Background(), from, to, false); err != nil {
			return err
		}
	}

	pod.Status = poddomain.StatusDestroyed
	now := time.Now().UTC()
	pod.DestroyedAt = &now
	pod.UpdatedAt = now
	return nil
}

func (a *Adapter) Start(ctx context.Context, id string) (poddomain.Connector, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	pod, ok := a.pods[id]
	if !ok {
		return nil, domain.ErrNotFound
	}

	if a.sm != nil {
		from := poddomain.StatusToState(pod.Status)
		to := poddomain.StateRunning
		if err := a.sm.Transition(ctx, from, to, false); err != nil {
			return nil, err
		}
	}

	pod.Status = poddomain.StatusRunning
	pod.UpdatedAt = time.Now().UTC()
	return &mockConnector{}, nil
}

func (a *Adapter) Stop(ctx context.Context, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	pod, ok := a.pods[id]
	if !ok {
		return domain.ErrNotFound
	}

	if a.sm != nil {
		from := poddomain.StatusToState(pod.Status)
		to := poddomain.StateStopped
		if err := a.sm.Transition(ctx, from, to, false); err != nil {
			return err
		}
	}

	pod.Status = poddomain.StatusStopped
	pod.UpdatedAt = time.Now().UTC()
	return nil
}

func (a *Adapter) Connect(_ context.Context, id string) (poddomain.Connector, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if _, ok := a.pods[id]; !ok {
		return nil, domain.ErrNotFound
	}
	return &mockConnector{}, nil
}
