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
	// Options come from spec overrides (aws.*); see launch.go. With
	// a launch template only explicitly set options are passed.
	cfg, err := parseLaunchConfig(spec)
	if err != nil {
		return nil, nil, fmt.Errorf("aws create: %w", err)
	}
	args := cfg.runInstancesArgs(spec)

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

// Connect resolves the instance's address per placement.connect
// (public by default, private, or a host template) and returns an
// SSH connector. The login is `ubuntu` (the
// Ubuntu AMIs' default) unless aws.ssh_user overrides it; the key
// comes from aws.ssh_key, else ssh's default identities.
func (a *Adapter) Connect(ctx context.Context, id string) (poddomain.Connector, error) {
	if err := sshconn.ValidID(id); err != nil {
		return nil, fmt.Errorf("aws connect: %w", err)
	}
	ov := poddomain.OverridesFromContext(ctx)
	pl, podName := poddomain.PlacementFromContext(ctx)
	if err := pl.Validate(); err != nil {
		return nil, fmt.Errorf("aws connect: %w", err)
	}
	region := sshconn.Str(ov, keyRegion)
	mode := pl.Mode()
	var host string
	if mode == poddomain.ConnectHost {
		var err error
		host, err = pl.ResolveHost(poddomain.HostVars{
			ID: id, Name: podName,
			Label: func(key string) (string, error) { return a.instanceTag(ctx, id, key, region) },
		})
		if err != nil {
			return nil, fmt.Errorf("aws connect: %w", err)
		}
	} else {
		query := "Reservations[0].Instances[0].[PublicIpAddress,PublicDnsName]"
		if mode == poddomain.ConnectPrivate {
			query = "Reservations[0].Instances[0].PrivateIpAddress"
		}
		args := []string{
			"ec2", "describe-instances", "--instance-ids", id,
			"--query", query, "--output", "text",
		}
		if region != "" {
			args = append(args, "--region", region)
		}
		stdout, stderr, err := a.run.Run(ctx, "aws", args...)
		if err != nil {
			return nil, fmt.Errorf("aws describe-instances: %w\nstderr: %s", err, stderr)
		}
		host = sshconn.Address(stdout)
		if host == "" {
			if mode == poddomain.ConnectPrivate {
				return nil, fmt.Errorf("aws: instance %q has no private address (terminated?)", id)
			}
			return nil, fmt.Errorf("aws: instance %q has no public address (stopped, or no public IP assigned; "+
				"set placement.connect: private for instances without one)", id)
		}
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

// PlacementSupport declares every placement field: the adapter maps
// all of them onto run-instances.
func (a *Adapter) PlacementSupport() []poddomain.PlacementField {
	return []poddomain.PlacementField{
		poddomain.PlacementTemplate, poddomain.PlacementNetwork,
		poddomain.PlacementFirewalls, poddomain.PlacementIdentityProfile,
		poddomain.PlacementLabels, poddomain.PlacementPublicIP,
		poddomain.PlacementConnect,
	}
}

// instanceTag reads one tag value of an instance (for {label:KEY}
// in placement.connect_host).
func (a *Adapter) instanceTag(ctx context.Context, id, key, region string) (string, error) {
	args := []string{
		"ec2", "describe-instances", "--instance-ids", id,
		"--query", "Reservations[0].Instances[0].Tags[?Key==`" + key + "`].Value | [0]",
		"--output", "text",
	}
	if region != "" {
		args = append(args, "--region", region)
	}
	stdout, stderr, err := a.run.Run(ctx, "aws", args...)
	if err != nil {
		return "", fmt.Errorf("aws describe-instances: %w\nstderr: %s", err, stderr)
	}
	v := sshconn.Address(stdout)
	if v == "" {
		return "", fmt.Errorf("aws: instance %q has no tag %q (needed by placement.connect_host)", id, key)
	}
	return v, nil
}
