package hetzner

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"hop.top/kit/go/console/output"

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
	run          runner
	pollInterval time.Duration
	readyTimeout time.Duration
}

// WithPollInterval sets the pause between ssh readiness probes.
func WithPollInterval(d time.Duration) Option {
	return func(a *Adapter) { a.pollInterval = d }
}

// WithReadyTimeout sets the default readiness budget; a
// hetzner.ready_timeout override wins.
func WithReadyTimeout(d time.Duration) Option {
	return func(a *Adapter) { a.readyTimeout = d }
}

// New creates a Hetzner adapter.
func New(opts ...Option) *Adapter {
	a := &Adapter{
		run:          &execRunner{},
		pollInterval: defaultPollInterval,
		readyTimeout: defaultReadyTimeout,
	}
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

// Create launches a server and returns once it is running and
// ssh-reachable, with a connector pinned to its host key. Overrides:
// hetzner.location (fsn1), hetzner.type (smallest shared type that
// fits spec.CPU/RAM, else cx23), hetzner.image (spec.Image, else
// ubuntu-24.04), hetzner.ssh_keys (required: names or ids of keys
// uploaded to the project), hetzner.ready_timeout (Go duration,
// default 5m). A server that never becomes reachable is destroyed
// so it does not keep billing.
//
// Hetzner Cloud offers no nested virtualization, so a server here
// can host devcontainers but not KVM guests.
func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	location := sshconn.Str(spec.Overrides, "hetzner.location")
	if location == "" {
		location = defaultLocation
	}
	serverType := sshconn.Str(spec.Overrides, "hetzner.type")
	if serverType == "" {
		var err error
		if serverType, err = typeFor(spec.CPU, spec.RAM); err != nil {
			return nil, nil, err
		}
	}
	image := sshconn.Str(spec.Overrides, "hetzner.image")
	if image == "" {
		image = spec.Image
	}
	if image == "" {
		image = defaultImage
	}
	keys := sshKeys(spec.Overrides["hetzner.ssh_keys"])
	if len(keys) == 0 {
		return nil, nil, errNoSSHKeys()
	}
	wait, err := readyTimeout(spec.Overrides, a.readyTimeout)
	if err != nil {
		return nil, nil, err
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
		"-o", "json",
	}
	for _, k := range keys {
		args = append(args, "--ssh-key", k)
	}

	stdout, stderr, err := a.run.Run(ctx, "hcloud", args...)
	if err != nil {
		return nil, nil, cliError("create server", stderr, err)
	}
	id := parseServerID(stdout)
	if id == "" {
		return nil, nil, &output.Error{
			Code: output.CodeGeneric,
			Message: fmt.Sprintf(
				"hcloud created server %q but returned no id: %s",
				name, strings.TrimSpace(stdout)),
			SuggestedFix: "find it with `hcloud server list` and " +
				"delete it with `hcloud server delete <id>`",
			ExitCode: 1,
		}
	}

	conn, err := a.waitReady(ctx, id, spec.Overrides, wait)
	if err != nil {
		a.cleanup(id)
		return nil, nil, err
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
	return pod, conn, nil
}

// cleanup destroys a server whose create did not finish. It runs
// on a fresh context: the caller's may already be cancelled, which
// is exactly when a server would otherwise leak.
func (a *Adapter) cleanup(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()
	_ = a.Destroy(ctx, id, poddomain.DestroyOpts{})
}

// Destroy deletes the server and forgets its pinned host keys.
// A server that is already gone counts as destroyed.
func (a *Adapter) Destroy(ctx context.Context, id string, opts poddomain.DestroyOpts) error {
	if err := sshconn.ValidID(id); err != nil {
		return &output.Error{
			Code:         output.CodeUsage,
			Message:      "hcloud delete: " + err.Error(),
			SuggestedFix: "pass the server id shown by `hcloud server list`",
			ExitCode:     2,
		}
	}
	_, stderr, err := a.run.Run(ctx, "hcloud", "server", "delete", id)
	if err != nil && !isGone(stderr) {
		return cliError("delete server "+id, stderr, err)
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
	conn, err := a.connect(ctx, id, poddomain.OverridesFromContext(ctx))
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// connect is Connect with the overrides passed explicitly: Create
// has them on the spec, later calls on the context.
func (a *Adapter) connect(
	ctx context.Context, id string, ov map[string]any,
) (*sshconn.Connector, error) {
	if err := sshconn.ValidID(id); err != nil {
		return nil, fmt.Errorf("hcloud connect: %w", err)
	}
	stdout, stderr, err := a.run.Run(ctx, "hcloud", "server", "ip", id)
	if err != nil {
		return nil, cliError("look up server "+id, stderr, err)
	}
	host := sshconn.Address(stdout)
	if host == "" {
		return nil, fmt.Errorf("hcloud: server %q has no public IPv4: %w", id, errNoAddress)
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

// parseServerID extracts the server id from `hcloud server create
// -o json`: {"server": {"id": N, ...}, ...}. A bare {"id": N} is
// accepted too. Empty when absent.
func parseServerID(stdout string) string {
	dec := json.NewDecoder(strings.NewReader(stdout))
	dec.UseNumber()
	var v struct {
		ID     json.Number `json:"id"`
		Server struct {
			ID json.Number `json:"id"`
		} `json:"server"`
	}
	if err := dec.Decode(&v); err != nil {
		return ""
	}
	if v.Server.ID != "" {
		return v.Server.ID.String()
	}
	return v.ID.String()
}
