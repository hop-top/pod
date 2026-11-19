package hetzner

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
// the hcloud CLI binary.
type Adapter struct {
	run runner
}

// New creates a Hetzner adapter.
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
	return poddomain.ProviderHetzner
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	// Basic implementation placeholder using hcloud.
	// Users can provide overrides like hetzner.location, hetzner.type, hetzner.image.

	location, _ := spec.Overrides["hetzner.location"].(string)
	if location == "" {
		location = "fsn1"
	}

	serverType, _ := spec.Overrides["hetzner.type"].(string)
	if serverType == "" {
		if spec.CPU == 1 && spec.RAM <= 2 {
			serverType = "cx11"
		} else if spec.CPU == 2 && spec.RAM <= 4 {
			serverType = "cx21"
		} else {
			serverType = "cx11"
		}
	}

	image, _ := spec.Overrides["hetzner.image"].(string)
	if image == "" {
		image = spec.Image
	}
	if image == "" {
		image = "ubuntu-22.04"
	}

	name := spec.Name
	if name == "" {
		name = "pod-hcloud-" + strings.ToLower(strings.ReplaceAll(time.Now().Format(time.RFC3339), ":", "-"))
	}

	args := []string{
		"server", "create",
		"--name", name,
		"--location", location,
		"--type", serverType,
		"--image", image,
	}

	// Add SSH keys if provided.
	if keys, ok := spec.Overrides["hetzner.ssh_keys"].([]string); ok {
		for _, k := range keys {
			args = append(args, "--ssh-key", k)
		}
	}

	stdout, stderr, err := a.run.Run(ctx, "hcloud", args...)
	if err != nil {
		return nil, nil, fmt.Errorf("hcloud create: %w\nstderr: %s", err, stderr)
	}

	// Simplified ID parsing.
	id := parseServerID(stdout)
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
		Metadata:  map[string]string{"server": id},
	}

	return pod, nil, nil // Connector implementation needed.
}

func (a *Adapter) Destroy(ctx context.Context, id string, opts poddomain.DestroyOpts) error {
	_, stderr, err := a.run.Run(ctx, "hcloud", "server", "delete", id)
	if err != nil {
		return fmt.Errorf("hcloud delete: %w\nstderr: %s", err, stderr)
	}
	if err := sshconn.ForgetHostKeys("hetzner", id); err != nil {
		return fmt.Errorf("hetzner: destroyed, but clearing pinned host keys failed: %w", err)
	}
	return nil
}

func (a *Adapter) Start(ctx context.Context, id string) (poddomain.Connector, error) {
	_, stderr, err := a.run.Run(ctx, "hcloud", "server", "poweron", id)
	if err != nil {
		return nil, fmt.Errorf("hcloud poweron: %w\nstderr: %s", err, stderr)
	}
	return nil, nil
}

func (a *Adapter) Stop(ctx context.Context, id string) error {
	_, stderr, err := a.run.Run(ctx, "hcloud", "server", "poweroff", id)
	if err != nil {
		return fmt.Errorf("hcloud poweroff: %w\nstderr: %s", err, stderr)
	}
	return nil
}

// Connect resolves the server's public IPv4 through hcloud and
// returns an SSH connector. Hetzner images, Ubuntu included, log
// in as `root`; hetzner.ssh_user overrides it and hetzner.ssh_key
// picks the identity file (default: ssh's own).
func (a *Adapter) Connect(ctx context.Context, id string) (poddomain.Connector, error) {
	if err := sshconn.ValidID(id); err != nil {
		return nil, fmt.Errorf("hcloud connect: %w", err)
	}
	ov := poddomain.OverridesFromContext(ctx)
	stdout, stderr, err := a.run.Run(ctx, "hcloud", "server", "ip", id)
	if err != nil {
		return nil, fmt.Errorf("hcloud server ip: %w\nstderr: %s", err, stderr)
	}
	host := sshconn.Address(stdout)
	if host == "" {
		return nil, fmt.Errorf("hcloud: server %q has no public IPv4", id)
	}
	user := sshconn.Str(ov, "hetzner.ssh_user")
	if user == "" {
		user = "root"
	}
	conn, err := sshconn.New("hetzner", id, poddomain.SSHConfig{
		Host: host, Port: 22, User: user,
		KeyPath: sshconn.Str(ov, "hetzner.ssh_key"),
	}, a.run)
	if err != nil {
		return nil, fmt.Errorf("hetzner connect: %w", err)
	}
	return conn, nil
}

func parseServerID(stdout string) string {
	// Implementation to extract ID from hcloud output.
	return ""
}
