package sprites

import (
	"context"
	"fmt"
	"strings"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Adapter = (*Adapter)(nil)

// wakeTimeout bounds Start's wake probe when the caller brought
// no deadline. Cold resume is 1-2s; 90s absorbs scheduler slack.
const wakeTimeout = 90 * time.Second

// Option configures an Adapter.
type Option func(*Adapter)

// WithRegion sets the default region sprites are placed in when
// the spec carries no sprites.region override.
func WithRegion(r string) Option {
	return func(a *Adapter) { a.region = r }
}

// Adapter implements poddomain.Adapter on Fly.io Sprites via the
// official Go SDK. Sprites are Fly Machines microVMs addressed
// by name: the name chosen at Create is the pod ID every other
// verb dials.
type Adapter struct {
	client SpritesClient
	region string
}

// New creates a Sprites adapter backed by the given client.
func New(
	client SpritesClient, opts ...Option,
) (*Adapter, error) {
	if client == nil {
		return nil, fmt.Errorf(
			"sprites: client must not be nil",
		)
	}
	a := &Adapter{client: client}
	for _, o := range opts {
		if o != nil {
			o(a)
		}
	}
	return a, nil
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderSprites
}

// Create provisions a sprite. Sprites run a managed Ubuntu
// environment on CPU-only microVMs, so spec fields the platform
// cannot honor are rejected up front rather than silently
// dropped: GPUs (no GPU tier), Image (no custom images), EnvVars
// (the SDK create call carries no environment), and Storage
// mounts (JuiceFS-backed disk only, no attachable volumes).
func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	if spec.GPUs.Count > 0 || spec.GPUs.Type != "" {
		return nil, nil, fmt.Errorf(
			"sprites: GPUs are not supported; " +
				"sprites are a CPU-only sandbox tier",
		)
	}
	if spec.Image != "" {
		return nil, nil, fmt.Errorf(
			"sprites: custom images are not supported; " +
				"sprites run a managed Ubuntu environment",
		)
	}
	if len(spec.EnvVars) > 0 {
		return nil, nil, fmt.Errorf(
			"sprites: env vars at create are not " +
				"supported by the SDK; set them per " +
				"command instead",
		)
	}
	if len(spec.Storage) > 0 {
		return nil, nil, fmt.Errorf(
			"sprites: storage mounts are not supported; " +
				"sprite disk persists on its own",
		)
	}

	region := a.region
	if v, ok :=
		spec.Overrides["sprites.region"].(string); ok &&
		v != "" {
		region = v
	}

	name := spec.Name
	if name == "" {
		name = "pod-sprite-" + strings.ToLower(
			strings.ReplaceAll(
				time.Now().UTC().Format(time.RFC3339),
				":", "-",
			),
		)
	}

	cfg := SpriteConfig{
		CPUs:      spec.CPU,
		RAMMB:     spec.RAM * 1024,
		StorageGB: spec.Disk,
		Region:    region,
	}

	if err := a.client.CreateSprite(
		ctx, name, cfg,
	); err != nil {
		return nil, nil, fmt.Errorf(
			"sprites: create sprite: %w", err,
		)
	}

	now := time.Now().UTC()
	meta := map[string]string{"sprite": name}
	if region != "" {
		meta["region"] = region
	}
	pod := &poddomain.Pod{
		ID:        name,
		Name:      name,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata:  meta,
	}

	conn := &spritesConnector{
		name:   name,
		client: a.client,
	}
	return pod, conn, nil
}

// Destroy deletes the sprite and its storage. DestroyOpts is
// advisory here like on the other SDK adapters: the API has one
// delete verb and no keep-storage variant.
func (a *Adapter) Destroy(
	ctx context.Context,
	id string,
	_ poddomain.DestroyOpts,
) error {
	if err := a.client.DeleteSprite(ctx, id); err != nil {
		return fmt.Errorf(
			"sprites: delete sprite: %w", err,
		)
	}
	return nil
}

// Start wakes a suspended sprite. The API (v0.0.1-rc48) has no
// resume verb — any request to the sprite wakes it — so Start
// runs a no-op command through the exec channel, which forces
// the VM back up (warm suspend resumes in 100-500ms with memory
// intact, cold in 1-2s with a fresh process tree) and proves it
// answers before a Connector is handed back.
func (a *Adapter) Start(
	ctx context.Context,
	id string,
) (poddomain.Connector, error) {
	// The wake probe is seconds-scale (cold resume 1-2s); cap it
	// so a wedged transport fails the verb instead of borrowing
	// Exec's long command leash.
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, wakeTimeout)
		defer cancel()
	}
	if _, _, err := a.client.Exec(
		ctx, id, "true",
	); err != nil {
		return nil, fmt.Errorf(
			"sprites: wake sprite: %w", err,
		)
	}
	return &spritesConnector{
		name:   id,
		client: a.client,
	}, nil
}

// Stop is advisory: the API (v0.0.1-rc48) has no suspend verb.
// Sprites suspend themselves — memory-frozen "warm" after ~30s
// idle, fully "cold" after extended idle — and compute billing
// stops with them, so once pod stops driving the sprite the
// platform delivers what Stop promises on its own. Neither mode
// is selectable; pod stop rides the idle timer and gets warm
// first, then cold. Disk persists across both; memory survives
// warm only.
//
// The sprite is still fetched so stopping a name that does not
// exist fails loudly instead of pretending to have paused it.
func (a *Adapter) Stop(
	ctx context.Context,
	id string,
) error {
	if _, err := a.client.GetSprite(ctx, id); err != nil {
		return fmt.Errorf(
			"sprites: stop sprite: %w", err,
		)
	}
	return nil
}

// Connect returns a Connector for an existing sprite. Sprites
// reconnect by name and wake on the first request, so this needs
// no network round-trip of its own.
func (a *Adapter) Connect(
	_ context.Context,
	id string,
) (poddomain.Connector, error) {
	return &spritesConnector{
		name:   id,
		client: a.client,
	}, nil
}
