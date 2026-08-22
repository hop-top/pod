// Package modal implements the pod adapter for Modal sandboxes
// (modal.com), wrapping the official Go SDK's gRPC control
// plane. Sandboxes are ephemeral GPU/CPU containers billed
// per-second: they can be created, executed in, and destroyed,
// but never paused — Stop and Start are honest errors, not
// pretend implementations.
package modal

import (
	"context"
	"fmt"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Adapter = (*Adapter)(nil)

// Defaults. Modal bills per second from create to terminate,
// so the lifetime defaults are deliberately short: an orphaned
// sandbox — crashed CLI, forgotten pod — self-terminates
// server-side after idleTimeout without activity and after
// defaultTimeout no matter what. Both are overridable per pod
// via modal.timeout / modal.idle_timeout.
const (
	defaultAppName     = "pod"
	defaultImage       = "debian:bookworm-slim"
	defaultTimeout     = 1 * time.Hour
	defaultIdleTimeout = 10 * time.Minute
)

// Option configures an Adapter.
type Option func(*Adapter)

// WithAppName sets the Modal App sandboxes are created under.
func WithAppName(name string) Option {
	return func(a *Adapter) { a.appName = name }
}

// WithImage sets the default registry image.
func WithImage(image string) Option {
	return func(a *Adapter) { a.image = image }
}

// WithTimeout sets the default maximum sandbox lifetime.
func WithTimeout(d time.Duration) Option {
	return func(a *Adapter) { a.timeout = d }
}

// WithIdleTimeout sets the default idle termination window.
func WithIdleTimeout(d time.Duration) Option {
	return func(a *Adapter) { a.idleTimeout = d }
}

// Adapter implements poddomain.Adapter on Modal sandboxes.
type Adapter struct {
	client      ModalClient
	appName     string
	image       string
	timeout     time.Duration
	idleTimeout time.Duration
}

// New creates a Modal adapter backed by the given client.
func New(client ModalClient, opts ...Option) (*Adapter, error) {
	if client == nil {
		return nil, fmt.Errorf(
			"modal: client must not be nil",
		)
	}
	a := &Adapter{
		client:      client,
		appName:     defaultAppName,
		image:       defaultImage,
		timeout:     defaultTimeout,
		idleTimeout: defaultIdleTimeout,
	}
	for _, o := range opts {
		// A nil Option binds when a call site passes a
		// literal nil; skipping it keeps New(client, nil)
		// from panicking (the 044592d defect class).
		if o == nil {
			continue
		}
		o(a)
	}
	return a, nil
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderModal
}

// overrideDuration reads a duration override, falling back to
// def. Validation already ran; a malformed value still errors
// rather than silently keeping the default.
func overrideDuration(
	overrides map[string]any, key string, def time.Duration,
) (time.Duration, error) {
	v, ok := overrides[key]
	if !ok {
		return def, nil
	}
	sv, ok := v.(string)
	if !ok {
		return 0, fmt.Errorf(
			"modal: %s must be a string "+
				"(duration format)", key,
		)
	}
	d, err := time.ParseDuration(sv)
	if err != nil {
		return 0, fmt.Errorf(
			"modal: invalid %s: %w", key, err,
		)
	}
	return d, nil
}

// gpuString renders a GPUSpec as Modal's "TYPE" / "TYPE:COUNT"
// reservation string. An empty type means no GPU regardless of
// count; a zero count with a type means one GPU.
func gpuString(g poddomain.GPUSpec) string {
	if g.Type == "" {
		return ""
	}
	if g.Count > 1 {
		return fmt.Sprintf("%s:%d", g.Type, g.Count)
	}
	return g.Type
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	if err := ValidateOverrides(spec.Overrides); err != nil {
		return nil, nil, err
	}

	appName := a.appName
	if v, ok := spec.Overrides["modal.app"].(string); ok &&
		v != "" {
		appName = v
	}

	image := a.image
	if spec.Image != "" {
		image = spec.Image
	}

	timeout, err := overrideDuration(
		spec.Overrides, "modal.timeout", a.timeout,
	)
	if err != nil {
		return nil, nil, err
	}
	idleTimeout, err := overrideDuration(
		spec.Overrides, "modal.idle_timeout", a.idleTimeout,
	)
	if err != nil {
		return nil, nil, err
	}
	if timeout <= 0 || idleTimeout <= 0 {
		return nil, nil, fmt.Errorf(
			"modal: timeout and idle_timeout must be "+
				"positive (got %s / %s); they are what "+
				"makes an orphaned sandbox self-terminate "+
				"instead of billing forever",
			timeout, idleTimeout,
		)
	}

	var ports []int
	if v, ok :=
		spec.Overrides["modal.unencrypted_ports"].(string); ok {
		ports, err = parsePorts(v)
		if err != nil {
			return nil, nil, err
		}
	}

	// A computer-use pod is only viewable through a tunnel, and
	// on Modal a tunnel port must be declared at create time —
	// as a PUBLIC unauthenticated endpoint. That exposure must
	// be the user's explicit call, never this adapter's, so a
	// computer-use spec without the override is refused here,
	// where the remedy can be named, rather than failing at
	// view time or exposing a port nobody asked for.
	if spec.ComputerUse && len(ports) == 0 {
		return nil, nil, fmt.Errorf(
			"modal: computer-use needs a tunnel port " +
				"declared at create time; set " +
				"modal.unencrypted_ports to the noVNC web " +
				"port. WARNING: declared ports become " +
				"PUBLIC unauthenticated internet endpoints " +
				"for the sandbox's lifetime",
		)
	}

	params := CreateParams{
		AppName:          appName,
		Image:            image,
		GPU:              gpuString(spec.GPUs),
		CPUCores:         float64(spec.CPU),
		MemoryMiB:        spec.RAM * 1024,
		Timeout:          timeout,
		IdleTimeout:      idleTimeout,
		Env:              spec.EnvVars,
		UnencryptedPorts: ports,
	}
	if spec.Name != "" {
		params.Tags = map[string]string{
			"pod.name": spec.Name,
		}
	}

	id, err := a.client.CreateSandbox(ctx, params)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"modal: create sandbox: %w", err,
		)
	}

	podName := id
	if spec.Name != "" {
		podName = spec.Name
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        id,
		Name:      podName,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata: map[string]string{
			"sandbox": id,
			"app":     appName,
			"image":   image,
		},
	}

	conn := &modalConnector{
		sandboxID: id,
		client:    a.client,
	}
	return pod, conn, nil
}

func (a *Adapter) Destroy(
	ctx context.Context,
	id string,
	_ poddomain.DestroyOpts,
) error {
	if err := a.client.TerminateSandbox(ctx, id); err != nil {
		return fmt.Errorf(
			"modal: terminate sandbox: %w", err,
		)
	}
	return nil
}

// Start is not supported. Modal sandboxes cannot be resumed:
// once terminated they are gone, and there is no paused state
// to resume from (filesystem snapshots exist but restore into a
// NEW sandbox, which is a create, not a start).
func (a *Adapter) Start(
	_ context.Context,
	_ string,
) (poddomain.Connector, error) {
	return nil, fmt.Errorf(
		"modal: start not supported; sandboxes cannot " +
			"be resumed, recreate instead",
	)
}

// Stop is not supported, and unlike e2b's advisory no-op it is
// an error on purpose: Modal bills per second until the sandbox
// terminates, so a nil return here would mark the pod stopped
// locally while it keeps running — and billing — remotely until
// its timeout expires. A pretend stop that costs money is worse
// than a refusal that names the real options.
func (a *Adapter) Stop(
	_ context.Context,
	_ string,
) error {
	return fmt.Errorf(
		"modal: stop not supported; the sandbox keeps " +
			"running (and billing per-second) until " +
			"destroyed or its timeout expires — use " +
			"destroy instead",
	)
}

func (a *Adapter) Connect(
	_ context.Context,
	id string,
) (poddomain.Connector, error) {
	return &modalConnector{
		sandboxID: id,
		client:    a.client,
	}, nil
}
