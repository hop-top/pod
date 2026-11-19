package digitalocean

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
// the doctl CLI binary.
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
// do.ready_timeout override wins.
func WithReadyTimeout(d time.Duration) Option {
	return func(a *Adapter) { a.readyTimeout = d }
}

// New creates a DigitalOcean adapter.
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
	return poddomain.ProviderDigitalOcean
}

// Create launches a droplet and returns once it is active and
// ssh-reachable, with a connector pinned to its host key. Overrides:
// do.region (nyc1), do.size (smallest basic size that fits
// spec.CPU/RAM, else s-2vcpu-4gb), do.image (spec.Image, else
// ubuntu-24-04-x64), do.ssh_keys (required: key ids or
// fingerprints registered with the account), do.ready_timeout
// (Go duration, default 5m). A droplet that never becomes
// reachable is destroyed so it does not keep billing.
func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	region := sshconn.Str(spec.Overrides, "do.region")
	if region == "" {
		region = defaultRegion
	}
	size := sshconn.Str(spec.Overrides, "do.size")
	if size == "" {
		var err error
		if size, err = sizeFor(spec.CPU, spec.RAM); err != nil {
			return nil, nil, err
		}
	}
	image := sshconn.Str(spec.Overrides, "do.image")
	if image == "" {
		image = spec.Image
	}
	if image == "" {
		image = defaultImage
	}
	keys := sshKeys(spec.Overrides["do.ssh_keys"])
	if len(keys) == 0 {
		return nil, nil, errNoSSHKeys()
	}
	wait, err := readyTimeout(spec.Overrides, a.readyTimeout)
	if err != nil {
		return nil, nil, err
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
		"--output", "json",
	}
	for _, k := range keys {
		args = append(args, "--ssh-keys", k)
	}

	stdout, stderr, err := a.run.Run(ctx, "doctl", args...)
	if err != nil {
		return nil, nil, cliError("create droplet", stderr, err)
	}
	id := parseDropletID(stdout)
	if id == "" {
		return nil, nil, &output.Error{
			Code: output.CodeGeneric,
			Message: fmt.Sprintf(
				"doctl created droplet %q but returned no id: %s",
				name, strings.TrimSpace(stdout)),
			SuggestedFix: "find it with `doctl compute droplet list` and " +
				"delete it with `doctl compute droplet delete <id>`",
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
		Metadata:  map[string]string{"droplet": id},
	}
	return pod, conn, nil
}

// cleanup destroys a droplet whose create did not finish. It runs
// on a fresh context: the caller's may already be cancelled, which
// is exactly when a droplet would otherwise leak.
func (a *Adapter) cleanup(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()
	_ = a.Destroy(ctx, id, poddomain.DestroyOpts{})
}

// Destroy deletes the droplet and forgets its pinned host keys.
// A droplet that is already gone counts as destroyed.
func (a *Adapter) Destroy(ctx context.Context, id string, opts poddomain.DestroyOpts) error {
	if err := sshconn.ValidID(id); err != nil {
		return &output.Error{
			Code:         output.CodeUsage,
			Message:      "doctl delete: " + err.Error(),
			SuggestedFix: "pass the droplet id shown by `doctl compute droplet list`",
			ExitCode:     2,
		}
	}
	_, stderr, err := a.run.Run(ctx, "doctl", "compute", "droplet", "delete", id, "--force")
	if err != nil && !isGone(stderr) {
		return cliError("delete droplet "+id, stderr, err)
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
		return nil, fmt.Errorf("doctl connect: %w", err)
	}
	stdout, stderr, err := a.run.Run(ctx, "doctl",
		"compute", "droplet", "get", id,
		"--format", "PublicIPv4", "--no-header")
	if err != nil {
		return nil, cliError("look up droplet "+id, stderr, err)
	}
	host := sshconn.Address(stdout)
	if host == "" {
		return nil, fmt.Errorf("doctl: droplet %q has no public IPv4: %w", id, errNoAddress)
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

// parseDropletID extracts the droplet id from `doctl ... --output
// json`: an array of droplets (create) or a single object. Empty
// when absent.
func parseDropletID(stdout string) string {
	dec := json.NewDecoder(strings.NewReader(stdout))
	dec.UseNumber()
	var many []struct {
		ID json.Number `json:"id"`
	}
	if err := dec.Decode(&many); err == nil {
		if len(many) > 0 {
			return many[0].ID.String()
		}
		return ""
	}
	dec = json.NewDecoder(strings.NewReader(stdout))
	dec.UseNumber()
	var one struct {
		ID json.Number `json:"id"`
	}
	if err := dec.Decode(&one); err == nil {
		return one.ID.String()
	}
	return ""
}
