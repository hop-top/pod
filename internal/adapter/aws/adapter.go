package aws

import (
	"context"
	"encoding/json"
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
// the aws CLI binary.
type Adapter struct {
	run runner
}

// New creates an AWS adapter.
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
	return poddomain.ProviderAWS
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	// Basic implementation placeholder using aws-cli.
	// Users can provide overrides like aws.region, aws.instance_type, aws.image_id.

	instanceType, _ := spec.Overrides["aws.instance_type"].(string)
	if instanceType == "" {
		if spec.CPU == 1 && spec.RAM <= 1 {
			instanceType = "t2.micro"
		} else if spec.CPU == 1 && spec.RAM <= 2 {
			instanceType = "t2.small"
		} else if spec.CPU == 2 && spec.RAM <= 4 {
			instanceType = "t2.medium"
		} else {
			instanceType = "t2.micro"
		}
	}

	imageID, _ := spec.Overrides["aws.image_id"].(string)
	if imageID == "" {
		imageID = spec.Image
	}
	if imageID == "" {
		// Use a dummy image ID if not provided, though typically required.
		imageID = "ami-xxxxxxxx"
	}

	args := []string{
		"ec2", "run-instances",
		"--image-id", imageID,
		"--instance-type", instanceType,
		"--count", "1",
		"--output", "json",
	}

	// Add region if provided.
	if region, ok := spec.Overrides["aws.region"].(string); ok && region != "" {
		args = append(args, "--region", region)
	}

	stdout, stderr, err := a.run.Run(ctx, "aws", args...)
	if err != nil {
		return nil, nil, fmt.Errorf("aws create: %w\nstderr: %s", err, stderr)
	}

	id := parseInstanceID(stdout)
	if id == "" {
		return nil, nil, fmt.Errorf("aws create: no instance id in run-instances output: %q", stdout)
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        id,
		Name:      spec.Name,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata:  map[string]string{"instance": id},
	}

	return pod, nil, nil // Connector implementation needed.
}

func (a *Adapter) Destroy(ctx context.Context, id string, opts poddomain.DestroyOpts) error {
	_, stderr, err := a.run.Run(ctx, "aws", "ec2", "terminate-instances", "--instance-ids", id)
	if err != nil {
		return fmt.Errorf("aws terminate: %w\nstderr: %s", err, stderr)
	}
	if err := sshconn.ForgetHostKeys("aws", id); err != nil {
		return fmt.Errorf("aws: destroyed, but clearing pinned host keys failed: %w", err)
	}
	return nil
}

func (a *Adapter) Start(ctx context.Context, id string) (poddomain.Connector, error) {
	_, stderr, err := a.run.Run(ctx, "aws", "ec2", "start-instances", "--instance-ids", id)
	if err != nil {
		return nil, fmt.Errorf("aws start: %w\nstderr: %s", err, stderr)
	}
	return nil, nil
}

func (a *Adapter) Stop(ctx context.Context, id string) error {
	_, stderr, err := a.run.Run(ctx, "aws", "ec2", "stop-instances", "--instance-ids", id)
	if err != nil {
		return fmt.Errorf("aws stop: %w\nstderr: %s", err, stderr)
	}
	return nil
}

// Connect resolves the instance's public address through the aws
// CLI and returns an SSH connector. The login is `ubuntu` (the
// Ubuntu AMIs' default) unless aws.ssh_user overrides it; the key
// comes from aws.ssh_key, else ssh's default identities.
func (a *Adapter) Connect(ctx context.Context, id string) (poddomain.Connector, error) {
	if err := sshconn.ValidID(id); err != nil {
		return nil, fmt.Errorf("aws connect: %w", err)
	}
	ov := poddomain.OverridesFromContext(ctx)
	args := []string{
		"ec2", "describe-instances", "--instance-ids", id,
		"--query", "Reservations[0].Instances[0].[PublicIpAddress,PublicDnsName]",
		"--output", "text",
	}
	if region := sshconn.Str(ov, "aws.region"); region != "" {
		args = append(args, "--region", region)
	}
	stdout, stderr, err := a.run.Run(ctx, "aws", args...)
	if err != nil {
		return nil, fmt.Errorf("aws describe-instances: %w\nstderr: %s", err, stderr)
	}
	host := sshconn.Address(stdout)
	if host == "" {
		return nil, fmt.Errorf("aws: instance %q has no public address (stopped, or no public IP assigned)", id)
	}
	user := sshconn.Str(ov, "aws.ssh_user")
	if user == "" {
		user = "ubuntu"
	}
	conn, err := sshconn.New("aws", id, poddomain.SSHConfig{
		Host: host, Port: 22, User: user,
		KeyPath: sshconn.Str(ov, "aws.ssh_key"),
	}, a.run)
	if err != nil {
		return nil, fmt.Errorf("aws connect: %w", err)
	}
	return conn, nil
}

// parseInstanceID extracts Instances[0].InstanceId from
// `aws ec2 run-instances --output json`; "" when absent.
func parseInstanceID(stdout string) string {
	var out struct {
		Instances []struct {
			InstanceID string `json:"InstanceId"`
		} `json:"Instances"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || len(out.Instances) == 0 {
		return ""
	}
	return out.Instances[0].InstanceID
}
