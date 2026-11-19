//go:build aws_emulator_e2e

package aws_test

// Drives the real aws adapter with the real aws CLI against the
// aws-emulator (see internal/adapter/aws/awsemu). The unit tests in
// this package inject a fake runner that never executes the CLI; these
// check that the argv the adapter builds is accepted by the CLI and
// that the output it parses is what the CLI prints.
//
// The assertions are about the adapter: which instance it launched,
// which one it stopped, what address it resolved. Emulator gaps
// (ModifyInstanceCpuOptions, NestedVirtualization in CpuOptions) are
// deliberately not exercised.

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"hop.top/pod/internal/adapter/aws"
	"hop.top/pod/internal/adapter/aws/awsemu"
	poddomain "hop.top/pod/internal/domain"
)

var instanceIDRe = regexp.MustCompile(`^i-[0-9a-f]+$`)

// isolate gives the test process an empty HOME/XDG tree (the adapter
// writes pinned host keys under it) and removes every AWS_* variable,
// so nothing real can be picked up even by accident.
func isolate(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "AWS_") {
			t.Setenv(name, "") // restores on cleanup
			os.Unsetenv(name)
		}
	}
}

func TestAWSAdapterAgainstEmulator(t *testing.T) {
	isolate(t)
	emu := awsemu.Start(t)
	t.Logf("emulator backend: %s", emu.Mode())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	a := aws.New(aws.WithRunner(emu))

	// Only Amazon Linux public parameters exist in the emulator.
	ami, err := emu.AWS(ctx, "ssm", "get-parameter",
		"--name", "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64",
		"--query", "Parameter.Value", "--output", "text")
	if err != nil || !strings.HasPrefix(ami, "ami-") {
		t.Fatalf("ami lookup = %q, %v", ami, err)
	}

	field := func(id, query string) string {
		t.Helper()
		out, err := emu.AWS(ctx, "ec2", "describe-instances", "--instance-ids", id,
			"--query", "Reservations[0].Instances[0]."+query, "--output", "text")
		if err != nil {
			t.Fatalf("describe %s: %v", id, err)
		}
		return out
	}
	wait := func(id, state string) {
		t.Helper()
		if _, err := emu.AWS(ctx, "ec2", "wait", "instance-"+state, "--instance-ids", id); err != nil {
			t.Fatalf("wait instance-%s: %v", state, err)
		}
	}

	var id string

	t.Run("Create", func(t *testing.T) {
		pod, _, err := a.Create(ctx, poddomain.PodSpec{
			Name: "emu-pod",
			Overrides: map[string]any{
				"aws.image_id":      ami,
				"aws.instance_type": "m7i.large",
				"aws.region":        awsemu.Region,
			},
		})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		id = pod.ID
		if !instanceIDRe.MatchString(id) {
			t.Fatalf("pod.ID = %q; want an instance id", id)
		}
		if pod.Metadata["instance"] != id || pod.Status != poddomain.StatusRunning {
			t.Errorf("pod = %+v", pod)
		}
		wait(id, "running")
		if got := field(id, "InstanceType"); got != "m7i.large" {
			t.Errorf("launched type = %q; want the aws.instance_type override", got)
		}
		if got := field(id, "ImageId"); got != ami {
			t.Errorf("launched image = %q; want aws.image_id %q", got, ami)
		}
	})
	if id == "" {
		t.Fatal("no instance; later steps need it")
	}

	t.Run("Connect", func(t *testing.T) {
		ip := field(id, "PublicIpAddress")
		if ip == "" || ip == "None" {
			t.Skip("emulator assigned no public ip")
		}
		conn, err := a.Connect(ctx, id)
		if err != nil {
			t.Fatalf("Connect: %v", err)
		}
		cfg := conn.SSHConfig()
		if cfg == nil || cfg.Host != ip || cfg.Port != 22 || cfg.User != "ubuntu" {
			t.Errorf("ssh config = %+v; want host %s, port 22, user ubuntu", cfg, ip)
		}
	})

	t.Run("Stop", func(t *testing.T) {
		if err := a.Stop(ctx, id); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		wait(id, "stopped")
		if got := field(id, "State.Name"); got != "stopped" {
			t.Errorf("state = %q; want stopped", got)
		}
	})

	t.Run("Start", func(t *testing.T) {
		if _, err := a.Start(ctx, id); err != nil {
			t.Fatalf("Start: %v", err)
		}
		wait(id, "running")
		if got := field(id, "State.Name"); got != "running" {
			t.Errorf("state = %q; want running", got)
		}
	})

	t.Run("Destroy", func(t *testing.T) {
		if err := a.Destroy(ctx, id, poddomain.DestroyOpts{}); err != nil {
			t.Fatalf("Destroy: %v", err)
		}
		wait(id, "terminated")
		if got := field(id, "State.Name"); got != "terminated" {
			t.Errorf("state = %q; want terminated", got)
		}
	})

	t.Run("StopUnknownInstanceFails", func(t *testing.T) {
		err := a.Stop(ctx, "i-0000000000000bad")
		if err == nil || !strings.Contains(err.Error(), "aws stop") {
			t.Errorf("Stop(unknown) = %v; want an aws stop error", err)
		}
	})
}
