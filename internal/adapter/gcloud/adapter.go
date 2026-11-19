package gcloud

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
// the gcloud CLI binary.
type Adapter struct {
	run runner
}

// New creates a GCP adapter.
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
	return poddomain.ProviderGCP
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	// Basic implementation placeholder using gcloud.
	// Users can provide overrides like gcp.project, gcp.zone, gcp.machine_type.

	zone, _ := spec.Overrides["gcp.zone"].(string)
	if zone == "" {
		zone = "us-central1-a"
	}

	machineType, _ := spec.Overrides["gcp.machine_type"].(string)
	if machineType == "" {
		if spec.CPU > 0 && spec.RAM > 0 {
			// Custom machine type: n1-custom-<cpu>-<ram_in_mb>
			machineType = fmt.Sprintf("n1-custom-%d-%d", spec.CPU, spec.RAM*1024)
		} else {
			machineType = "n1-standard-1"
		}
	}

	image, _ := spec.Overrides["gcp.image"].(string)
	if image == "" {
		image = spec.Image
	}
	if image == "" {
		image = "projects/ubuntu-os-cloud/global/images/family/ubuntu-2204-lts"
	}

	name := spec.Name
	if name == "" {
		name = "pod-gcp-" + strings.ToLower(strings.ReplaceAll(time.Now().Format(time.RFC3339), ":", "-"))
	}

	args := []string{
		"compute", "instances", "create", name,
		"--zone", zone,
		"--machine-type", machineType,
		"--image", image,
		"--quiet",
	}

	if spec.Disk > 0 {
		args = append(args, "--boot-disk-size", fmt.Sprintf("%dGB", spec.Disk))
	}

	// Add project if provided.
	if project, ok := spec.Overrides["gcp.project"].(string); ok && project != "" {
		args = append(args, "--project", project)
	}

	_, stderr, err := a.run.Run(ctx, "gcloud", args...)
	if err != nil {
		return nil, nil, fmt.Errorf("gcloud create: %w\nstderr: %s", err, stderr)
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        name,
		Name:      name,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata:  map[string]string{"instance": name, "zone": zone},
	}

	return pod, nil, nil // Connector implementation needed.
}

// projectFlag returns ["--project", p] when the pod's spec carried
// a gcp.project override (attached to ctx by callers via
// poddomain.WithOverrides), nil otherwise — gcloud then falls back
// to its ambient configured project, matching Create's behavior
// when the spec omits the override. Mutations receive only the
// instance id, so without this flag every zone lookup and mutation
// silently targets the ambient project — the wrong one as soon as
// the override and the ambient config diverge.
func projectFlag(ctx context.Context) []string {
	overrides := poddomain.OverridesFromContext(ctx)
	if p, _ := overrides["gcp.project"].(string); p != "" {
		return []string{"--project", p}
	}
	return nil
}

// resolveZone looks up the zone an instance lives in. gcloud rejects
// zone-less mutations ("Underspecified resource [x]. Specify the
// [--zone] flag.", measured live), and Destroy/Start/Stop receive
// only the id, so the zone must be resolved before every mutation.
// The lookup itself is project-scoped, hence projectFlag here too:
// without it a pod pinned to another project is simply "not found".
func (a *Adapter) resolveZone(ctx context.Context, id string) (string, error) {
	args := append([]string{
		"compute", "instances", "list",
		"--filter", "name=" + id,
		"--format", "value(zone)",
	}, projectFlag(ctx)...)
	stdout, stderr, err := a.run.Run(ctx, "gcloud", args...)
	if err != nil {
		return "", fmt.Errorf("gcloud zone lookup: %w\nstderr: %s", err, stderr)
	}
	zone := strings.TrimSpace(stdout)
	if zone == "" {
		return "", fmt.Errorf("gcloud: instance %q not found", id)
	}
	return zone, nil
}

func (a *Adapter) Destroy(ctx context.Context, id string, opts poddomain.DestroyOpts) error {
	zone, err := a.resolveZone(ctx, id)
	if err != nil {
		return err
	}
	args := append([]string{
		"compute", "instances", "delete", id, "--zone", zone, "--quiet",
	}, projectFlag(ctx)...)
	_, stderr, err := a.run.Run(ctx, "gcloud", args...)
	if err != nil {
		return fmt.Errorf("gcloud delete: %w\nstderr: %s", err, stderr)
	}
	if err := sshconn.ForgetHostKeys("gcloud", id); err != nil {
		return fmt.Errorf("gcloud: destroyed, but clearing pinned host keys failed: %w", err)
	}
	return nil
}

func (a *Adapter) Start(ctx context.Context, id string) (poddomain.Connector, error) {
	zone, err := a.resolveZone(ctx, id)
	if err != nil {
		return nil, err
	}
	args := append([]string{
		"compute", "instances", "start", id, "--zone", zone, "--quiet",
	}, projectFlag(ctx)...)
	_, stderr, err := a.run.Run(ctx, "gcloud", args...)
	if err != nil {
		return nil, fmt.Errorf("gcloud start: %w\nstderr: %s", err, stderr)
	}
	return nil, nil
}

func (a *Adapter) Stop(ctx context.Context, id string) error {
	zone, err := a.resolveZone(ctx, id)
	if err != nil {
		return err
	}
	args := append([]string{
		"compute", "instances", "stop", id, "--zone", zone, "--quiet",
	}, projectFlag(ctx)...)
	_, stderr, err := a.run.Run(ctx, "gcloud", args...)
	if err != nil {
		return fmt.Errorf("gcloud stop: %w\nstderr: %s", err, stderr)
	}
	return nil
}

// Connect resolves the instance's external NAT IP through gcloud
// and returns an SSH connector. Like `gcloud compute ssh`, the
// login defaults to the local username and the key to
// ~/.ssh/google_compute_engine; gcp.ssh_user and gcp.ssh_key
// override them. The connector speaks plain ssh to the address,
// so the key must already be authorized (metadata or OS Login);
// `gcloud compute ssh` is what installs it the first time.
func (a *Adapter) Connect(ctx context.Context, id string) (poddomain.Connector, error) {
	if err := sshconn.ValidID(id); err != nil {
		return nil, fmt.Errorf("gcloud connect: %w", err)
	}
	ov := poddomain.OverridesFromContext(ctx)
	zone, err := a.resolveZone(ctx, id)
	if err != nil {
		return nil, err
	}
	args := append([]string{
		"compute", "instances", "describe", id, "--zone", zone,
		"--format", "value(networkInterfaces[0].accessConfigs[0].natIP)",
	}, projectFlag(ctx)...)
	stdout, stderr, err := a.run.Run(ctx, "gcloud", args...)
	if err != nil {
		return nil, fmt.Errorf("gcloud describe: %w\nstderr: %s", err, stderr)
	}
	host := sshconn.Address(stdout)
	if host == "" {
		return nil, fmt.Errorf("gcloud: instance %q has no external IP", id)
	}
	user := sshconn.Str(ov, "gcp.ssh_user")
	if user == "" {
		user = os.Getenv("USER")
	}
	if user == "" {
		return nil, fmt.Errorf("gcloud: no ssh user: set gcp.ssh_user")
	}
	key := sshconn.Str(ov, "gcp.ssh_key")
	if key == "" {
		if home, err := os.UserHomeDir(); err == nil {
			key = filepath.Join(home, ".ssh", "google_compute_engine")
		}
	}
	conn, err := sshconn.New("gcloud", id, poddomain.SSHConfig{
		Host: host, Port: 22, User: user, KeyPath: key,
	}, a.run)
	if err != nil {
		return nil, fmt.Errorf("gcloud connect: %w", err)
	}
	return conn, nil
}
