package digitalocean

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"hop.top/pod/internal/adapter/sshconn"
	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Adapter = (*Adapter)(nil)

// runner abstracts command execution for testability.
type runner interface {
	Run(
		ctx context.Context,
		name string,
		args ...string,
	) (stdout, stderr string, err error)
}

// execRunner shells out via os/exec.
type execRunner struct{}

func (r *execRunner) Run(
	ctx context.Context,
	name string,
	args ...string,
) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

// Option configures an Adapter.
type Option func(*Adapter)

// WithRunner injects a custom runner (test double).
func WithRunner(r runner) Option {
	return func(a *Adapter) { a.run = r }
}

// Adapter implements poddomain.Adapter by shelling out to
// the doctl CLI binary.
type Adapter struct {
	run runner
}

// New creates a DigitalOcean adapter.
func New(opts ...Option) *Adapter {
	a := &Adapter{run: &execRunner{}}
	for _, o := range opts {
		// A nil Option is skipped rather than called: cmd/pod's
		// discovery passes New(nil) at some call sites, and nil
		// binds as a single nil Option, not an empty slice.
		if o == nil {
			continue
		}
		o(a)
	}
	return a
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderDigitalOcean
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	// Basic implementation placeholder using doctl.
	// Users can provide overrides like do.region, do.size, do.image.

	region, _ := spec.Overrides["do.region"].(string)
	if region == "" {
		region = "nyc1"
	}

	size, _ := spec.Overrides["do.size"].(string)
	if size == "" {
		if spec.CPU > 0 && spec.RAM > 0 {
			// Basic inference: s-<cpu>vcpu-<ram>gb
			size = fmt.Sprintf("s-%dvcpu-%dgb", spec.CPU, spec.RAM)
		} else {
			size = "s-1vcpu-1gb"
		}
	}

	image, _ := spec.Overrides["do.image"].(string)
	if image == "" {
		image = spec.Image
	}
	if image == "" {
		image = "ubuntu-22-04-x64"
	}

	name := spec.Name
	if name == "" {
		name = "pod-do-" + strings.ToLower(strings.ReplaceAll(time.Now().Format(time.RFC3339), ":", "-"))
	}

	args := []string{
		"compute", "droplet", "create", name,
		"--region", region,
		"--size", size,
		"--image", image,
		"--wait",
	}

	// Add SSH keys if provided.
	if keys, ok := spec.Overrides["do.ssh_keys"].([]string); ok {
		for _, k := range keys {
			args = append(args, "--ssh-keys", k)
		}
	}

	stdout, stderr, err := a.run.Run(ctx, "doctl", args...)
	if err != nil {
		return nil, nil, fmt.Errorf("doctl create: %w\nstderr: %s", err, stderr)
	}

	// Simplified ID parsing.
	id := parseDropletID(stdout)
	if id == "" {
		id = name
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
		Metadata:  map[string]string{"droplet": id},
	}

	return pod, nil, nil // Connector implementation needed.
}

func (a *Adapter) Destroy(ctx context.Context, id string, opts poddomain.DestroyOpts) error {
	_, stderr, err := a.run.Run(ctx, "doctl", "compute", "droplet", "delete", id, "--force")
	if err != nil {
		return fmt.Errorf("doctl delete: %w\nstderr: %s", err, stderr)
	}
	if err := sshconn.ForgetHostKeys("digitalocean", id); err != nil {
		return fmt.Errorf("digitalocean: destroyed, but clearing pinned host keys failed: %w", err)
	}
	return nil
}

func (a *Adapter) Start(ctx context.Context, id string) (poddomain.Connector, error) {
	_, stderr, err := a.run.Run(ctx, "doctl", "compute", "droplet-action", "power-on", id, "--wait")
	if err != nil {
		return nil, fmt.Errorf("doctl power-on: %w\nstderr: %s", err, stderr)
	}
	return nil, nil
}

func (a *Adapter) Stop(ctx context.Context, id string) error {
	_, stderr, err := a.run.Run(ctx, "doctl", "compute", "droplet-action", "power-off", id, "--wait")
	if err != nil {
		return fmt.Errorf("doctl power-off: %w\nstderr: %s", err, stderr)
	}
	return nil
}

// Connect resolves the droplet's public IPv4 through doctl and
// returns an SSH connector. DigitalOcean images, Ubuntu included,
// log in as `root`; do.ssh_user overrides it and do.ssh_key picks
// the identity file (default: ssh's own).
func (a *Adapter) Connect(ctx context.Context, id string) (poddomain.Connector, error) {
	if err := sshconn.ValidID(id); err != nil {
		return nil, fmt.Errorf("doctl connect: %w", err)
	}
	ov := poddomain.OverridesFromContext(ctx)
	stdout, stderr, err := a.run.Run(ctx, "doctl",
		"compute", "droplet", "get", id,
		"--format", "PublicIPv4", "--no-header")
	if err != nil {
		return nil, fmt.Errorf("doctl droplet get: %w\nstderr: %s", err, stderr)
	}
	host := sshconn.Address(stdout)
	if host == "" {
		return nil, fmt.Errorf("doctl: droplet %q has no public IPv4", id)
	}
	user := sshconn.Str(ov, "do.ssh_user")
	if user == "" {
		user = "root"
	}
	conn, err := sshconn.New("digitalocean", id, poddomain.SSHConfig{
		Host: host, Port: 22, User: user,
		KeyPath: sshconn.Str(ov, "do.ssh_key"),
	}, a.run)
	if err != nil {
		return nil, fmt.Errorf("digitalocean connect: %w", err)
	}
	return conn, nil
}

func parseDropletID(stdout string) string {
	// Implementation to extract ID from doctl output table or JSON.
	return ""
}
