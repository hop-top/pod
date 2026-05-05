package sshonly

import (
	"context"
	"fmt"
	"sync"
	"time"

	"hop.top/kit/go/runtime/domain"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Adapter = (*Adapter)(nil)

// Pinger verifies SSH reachability. Extracted for testability.
type Pinger interface {
	Ping(ctx context.Context, host string, port int) error
}

// sshOverrides stores the SSH details extracted from PodSpec.
type sshOverrides struct {
	Host    string
	Port    int
	User    string
	KeyPath string
}

// Adapter manages BYO (bring-your-own) machines. The user
// already has a box; pod manages sessions on top.
type Adapter struct {
	mu     sync.RWMutex
	pods   map[string]sshOverrides
	seq    int
	sm     *domain.StateMachine
	pinger Pinger
}

// New creates an SSH-only adapter. pinger must not be nil.
func New(sm *domain.StateMachine, pinger Pinger) (*Adapter, error) {
	if pinger == nil {
		return nil, fmt.Errorf("sshonly: pinger must not be nil")
	}
	return &Adapter{
		pods:   make(map[string]sshOverrides),
		sm:     sm,
		pinger: pinger,
	}, nil
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderSSH
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	ov, err := extractOverrides(spec.Overrides)
	if err != nil {
		return nil, nil, fmt.Errorf("sshonly: %w", err)
	}

	if err := a.pinger.Ping(ctx, ov.Host, ov.Port); err != nil {
		return nil, nil, fmt.Errorf(
			"sshonly: host unreachable: %w", err,
		)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.seq++
	id := fmt.Sprintf("ssh-%d", a.seq)

	name := spec.Name
	if name == "" {
		name = id
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        id,
		Name:      name,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
	}

	a.pods[id] = ov

	conn := newSSHConnector(poddomain.SSHConfig{
		Host:    ov.Host,
		Port:    ov.Port,
		User:    ov.User,
		KeyPath: ov.KeyPath,
	}, nil)

	return pod, conn, nil
}

// Destroy is a no-op — the user manages their own hardware.
// Pod deletion happens in the repository layer.
func (a *Adapter) Destroy(
	_ context.Context, id string, _ poddomain.DestroyOpts,
) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.pods, id)
	return nil
}

// Start verifies SSH reachability and returns a connector.
func (a *Adapter) Start(
	ctx context.Context, id string,
) (poddomain.Connector, error) {
	a.mu.RLock()
	ov, ok := a.pods[id]
	a.mu.RUnlock()

	if !ok {
		return nil, domain.ErrNotFound
	}

	if err := a.pinger.Ping(ctx, ov.Host, ov.Port); err != nil {
		return nil, fmt.Errorf(
			"sshonly: host unreachable: %w", err,
		)
	}

	return newSSHConnector(poddomain.SSHConfig{
		Host:    ov.Host,
		Port:    ov.Port,
		User:    ov.User,
		KeyPath: ov.KeyPath,
	}, nil), nil
}

// Stop is advisory — returns nil without acting. The user
// manages their own machine power. State transitions are
// handled by PodService, not the adapter.
func (a *Adapter) Stop(
	_ context.Context, _ string,
) error {
	return nil
}

// Connect builds an SSHConfig from stored overrides.
func (a *Adapter) Connect(
	_ context.Context, id string,
) (poddomain.Connector, error) {
	a.mu.RLock()
	ov, ok := a.pods[id]
	a.mu.RUnlock()

	if !ok {
		return nil, domain.ErrNotFound
	}

	return newSSHConnector(poddomain.SSHConfig{
		Host:    ov.Host,
		Port:    ov.Port,
		User:    ov.User,
		KeyPath: ov.KeyPath,
	}, nil), nil
}

// extractOverrides reads SSH details from PodSpec.Overrides.
//
// Keys:
//   - ssh.host (string, required)
//   - ssh.port (int, default 22)
//   - ssh.user (string, default "root")
//   - ssh.key  (string, optional)
func extractOverrides(m map[string]any) (sshOverrides, error) {
	if m == nil {
		return sshOverrides{}, fmt.Errorf(
			"missing overrides map",
		)
	}

	host, _ := m["ssh.host"].(string)
	if host == "" {
		return sshOverrides{}, fmt.Errorf(
			"ssh.host is required",
		)
	}

	port := 22
	if v, ok := m["ssh.port"]; ok {
		switch p := v.(type) {
		case int:
			port = p
		case float64:
			port = int(p)
		}
	}

	user := "root"
	if v, ok := m["ssh.user"].(string); ok && v != "" {
		user = v
	}

	keyPath, _ := m["ssh.key"].(string)

	return sshOverrides{
		Host:    host,
		Port:    port,
		User:    user,
		KeyPath: keyPath,
	}, nil
}
