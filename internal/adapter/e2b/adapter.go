package e2b

import (
	"context"
	"fmt"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Adapter = (*Adapter)(nil)

// Option configures an Adapter.
type Option func(*Adapter)

// WithTemplate sets the default sandbox template.
func WithTemplate(t string) Option {
	return func(a *Adapter) { a.template = t }
}

// WithTimeout sets the default sandbox timeout.
func WithTimeout(d time.Duration) Option {
	return func(a *Adapter) { a.timeout = d }
}

// Adapter implements poddomain.Adapter using the E2B
// sandbox HTTP API.
type Adapter struct {
	client   E2BClient
	template string
	timeout  time.Duration
}

// New creates an E2B adapter backed by the given client.
func New(
	client E2BClient, opts ...Option,
) (*Adapter, error) {
	if client == nil {
		return nil, fmt.Errorf(
			"e2b: client must not be nil",
		)
	}
	a := &Adapter{client: client}
	for _, o := range opts {
		o(a)
	}
	return a, nil
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderE2B
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	tpl := a.template
	if v, ok :=
		spec.Overrides["e2b.template"].(string); ok &&
		v != "" {
		tpl = v
	}
	if tpl == "" {
		return nil, nil, fmt.Errorf(
			"e2b: e2b.template is required",
		)
	}

	timeout := a.timeout
	if v, ok :=
		spec.Overrides["e2b.timeout"].(string); ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, nil, fmt.Errorf(
				"e2b: invalid e2b.timeout: %w", err,
			)
		}
		timeout = d
	}

	if timeout < 0 {
		return nil, nil, fmt.Errorf(
			"e2b: timeout must not be negative",
		)
	}
	timeoutSec := 0
	if timeout > 0 {
		timeoutSec = int(
			(timeout + time.Second - 1) / time.Second,
		)
	}

	info, err := a.client.CreateSandbox(
		ctx, tpl, timeoutSec,
	)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"e2b: create sandbox: %w", err,
		)
	}

	podName := info.ID
	if spec.Name != "" {
		podName = spec.Name
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        info.ID,
		Name:      podName,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata: map[string]string{
			"template": tpl,
			"sandbox":  info.ID,
		},
	}

	conn := &e2bConnector{
		sandboxID: info.ID,
		client:    a.client,
	}
	return pod, conn, nil
}

func (a *Adapter) Destroy(
	ctx context.Context,
	id string,
	_ poddomain.DestroyOpts,
) error {
	if err := a.client.KillSandbox(ctx, id); err != nil {
		return fmt.Errorf(
			"e2b: kill sandbox: %w", err,
		)
	}
	return nil
}

// Start is a no-op for E2B. Sandboxes are ephemeral and
// cannot be resumed; recreate instead.
func (a *Adapter) Start(
	_ context.Context,
	_ string,
) (poddomain.Connector, error) {
	return nil, fmt.Errorf(
		"e2b: start not supported; " +
			"sandboxes are ephemeral, recreate instead",
	)
}

// Stop is a no-op for E2B. Sandboxes are ephemeral;
// use Destroy to terminate.
func (a *Adapter) Stop(
	_ context.Context,
	_ string,
) error {
	return nil
}

func (a *Adapter) Connect(
	_ context.Context,
	id string,
) (poddomain.Connector, error) {
	return &e2bConnector{
		sandboxID: id,
		client:    a.client,
	}, nil
}
