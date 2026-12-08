package openshell

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

type recordedCall struct {
	name string
	args []string
}

type fakeRunner struct {
	calls []recordedCall
	fn    func(ctx context.Context, name string, args ...string) (string, string, error)
}

func (f *fakeRunner) Run(
	ctx context.Context,
	name string,
	args ...string,
) (string, string, error) {
	cp := make([]string, len(args))
	copy(cp, args)
	f.calls = append(f.calls, recordedCall{name: name, args: cp})
	if f.fn != nil {
		return f.fn(ctx, name, cp...)
	}
	return "", "", nil
}

const sampleSSHConfig = `Host openshell-agent-1
    User sandbox
    ProxyCommand openshell ssh-proxy --gateway-name prod-gw --name agent-1
    StrictHostKeyChecking no
    UserKnownHostsFile /dev/null
`

func TestNew_SkipsNilOptionsAndProvider(t *testing.T) {
	a := New(nil)
	if a.Provider() != poddomain.ProviderOpenShell {
		t.Fatalf("Provider() = %v, want ProviderOpenShell", a.Provider())
	}
	r := &fakeRunner{}
	a2 := New(nil, WithRunner(r), nil, WithForwardStarter(nil))
	if a2.run != r {
		t.Fatal("WithRunner option was not applied")
	}
	if a2.startForward == nil {
		t.Fatal("WithForwardStarter(nil) clobbered default starter")
	}
}

func TestCreate_FullArgvAndJSONParse(t *testing.T) {
	var seenPolicyPath string
	var seenPolicyMode os.FileMode

	r := &fakeRunner{
		fn: func(_ context.Context, _ string, args ...string) (string, string, error) {
			for i := 0; i < len(args)-1; i++ {
				if args[i] == "--policy" {
					seenPolicyPath = args[i+1]
					if fi, err := os.Stat(seenPolicyPath); err == nil {
						seenPolicyMode = fi.Mode().Perm()
					}
				}
			}
			if containsSubcmd(args, "sandbox", "create") {
				return `{"id":"sbx-uuid-1","name":"agent-1","phase":"Ready"}`, "", nil
			}
			if containsSubcmd(args, "sandbox", "ssh-config") {
				return sampleSSHConfig, "", nil
			}
			return "", "", nil
		},
	}

	a := New(WithRunner(r))
	pod, conn, err := a.Create(context.Background(), poddomain.PodSpec{
		Provider: poddomain.ProviderOpenShell,
		Name:     "agent-1",
		Image:    "ignored-when-from-set",
		CPU:      4,
		RAM:      8,
		GPUs:     poddomain.GPUSpec{Count: 1},
		EnvVars: map[string]string{
			"Z_VAR": "last",
			"A_VAR": "first",
		},
		Overrides: map[string]any{
			"openshell.gateway":          "prod-gw",
			"openshell.gateway_endpoint": "https://gw.internal:8443",
			"openshell.from":             "/tmp/rootfs.tar.gz",
			"openshell.providers":        []string{"github", "openai"},
			"openshell.cedar_policy":     "permit(principal, action, resource);",
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if conn == nil {
		t.Fatal("expected non-nil connector")
	}
	if seenPolicyPath == "" {
		t.Fatal("expected --policy path to be passed during create")
	}
	if seenPolicyMode != 0o600 {
		t.Errorf("policy temp file mode = %o, want 0600", seenPolicyMode)
	}
	if _, err := os.Stat(seenPolicyPath); !os.IsNotExist(err) {
		t.Errorf("inline policy temp file not cleaned up after Create: %v", err)
	}

	wantArgs := []string{
		"--gateway", "prod-gw",
		"--gateway-endpoint", "https://gw.internal:8443",
		"sandbox", "create",
		"--detach", "--no-tty", "--output", "json",
		"--name", "agent-1",
		"--from", "/tmp/rootfs.tar.gz",
		"--cpu", "4",
		"--memory", "8Gi",
		"--gpu", "1",
		"--env", "A_VAR=first",
		"--env", "Z_VAR=last",
		"--no-auto-providers",
		"--provider", "github",
		"--provider", "openai",
		"--policy", seenPolicyPath,
	}
	if len(r.calls) < 1 {
		t.Fatal("expected at least 1 CLI invocation")
	}
	if r.calls[0].name != "openshell" {
		t.Errorf("binary = %q, want openshell", r.calls[0].name)
	}
	if !reflect.DeepEqual(r.calls[0].args, wantArgs) {
		t.Errorf("create args =\n  %v\nwant\n  %v", r.calls[0].args, wantArgs)
	}

	if pod.ID != "agent-1" || pod.Name != "agent-1" {
		t.Errorf("pod ID/Name = %q/%q, want agent-1/agent-1", pod.ID, pod.Name)
	}
	if pod.Status != poddomain.StatusRunning || !pod.Active {
		t.Errorf("pod Status/Active = %v/%v, want running/true", pod.Status, pod.Active)
	}
	if pod.Metadata["sandbox"] != "agent-1" ||
		pod.Metadata["sandbox_id"] != "sbx-uuid-1" ||
		pod.Metadata["phase"] != "Ready" {
		t.Errorf("unexpected metadata: %+v", pod.Metadata)
	}
	if _, hasWS := pod.Metadata["workspace"]; hasWS {
		t.Errorf("metadata must not contain workspace: %+v", pod.Metadata)
	}
}

func TestCreate_TemplateAndImageFallback(t *testing.T) {
	t.Run("template omits workload flags", func(t *testing.T) {
		r := &fakeRunner{
			fn: func(_ context.Context, _ string, args ...string) (string, string, error) {
				if containsSubcmd(args, "sandbox", "create") {
					return `{"name":"auto-sbx-42"}`, "", nil
				}
				return "", "", errors.New("no ssh")
			},
		}
		a := New(WithRunner(r))
		pod, _, err := a.Create(context.Background(), poddomain.PodSpec{
			Overrides: map[string]any{"openshell.template": "rust-dev"},
		})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if pod.ID != "auto-sbx-42" || pod.Name != "auto-sbx-42" {
			t.Errorf("auto-named pod = %q/%q, want auto-sbx-42", pod.ID, pod.Name)
		}
		want := []string{
			"sandbox", "create", "--detach", "--no-tty", "--output", "json",
			"--template", "rust-dev",
		}
		if !reflect.DeepEqual(r.calls[0].args, want) {
			t.Errorf("args = %v, want %v", r.calls[0].args, want)
		}
	})

	t.Run("spec.Image maps to --from when openshell.from unset", func(t *testing.T) {
		r := &fakeRunner{
			fn: func(_ context.Context, _ string, args ...string) (string, string, error) {
				if containsSubcmd(args, "sandbox", "create") {
					return `{}`, "", nil
				}
				return "", "", errors.New("no ssh")
			},
		}
		a := New(WithRunner(r))
		pod, _, err := a.Create(context.Background(), poddomain.PodSpec{
			Name:  "img-fallback",
			Image: "ubuntu:24.04",
		})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if pod.ID != "img-fallback" {
			t.Errorf("fallback ID = %q, want img-fallback", pod.ID)
		}
		want := []string{
			"sandbox", "create", "--detach", "--no-tty", "--output", "json",
			"--name", "img-fallback",
			"--from", "ubuntu:24.04",
		}
		if !reflect.DeepEqual(r.calls[0].args, want) {
			t.Errorf("args = %v, want %v", r.calls[0].args, want)
		}
	})
}

func TestCreate_ErrorCasesAndInlineCleanup(t *testing.T) {
	t.Run("inline cedar cleaned up on CLI error", func(t *testing.T) {
		var seenPolicy string
		r := &fakeRunner{
			fn: func(_ context.Context, _ string, args ...string) (string, string, error) {
				for i := 0; i < len(args)-1; i++ {
					if args[i] == "--policy" {
						seenPolicy = args[i+1]
					}
				}
				return "", "gateway rejected", errors.New("exit status 1")
			},
		}
		a := New(WithRunner(r))
		_, _, err := a.Create(context.Background(), poddomain.PodSpec{
			Name: "fail-sbx",
			Overrides: map[string]any{
				"openshell.cedar_policy": "forbid(principal, action, resource);",
			},
		})
		if err == nil || !strings.Contains(err.Error(), "gateway rejected") {
			t.Fatalf("err = %v, want stderr wrapped", err)
		}
		if seenPolicy == "" {
			t.Fatal("expected temp policy file path to be passed")
		}
		if _, statErr := os.Stat(seenPolicy); !os.IsNotExist(statErr) {
			t.Errorf("inline policy file survived Create error: %v", statErr)
		}
	})

	t.Run("missing name in JSON and spec fails", func(t *testing.T) {
		r := &fakeRunner{
			fn: func(_ context.Context, _ string, _ ...string) (string, string, error) {
				return `{"id":"uuid-only"}`, "", nil
			},
		}
		_, _, err := New(WithRunner(r)).Create(context.Background(), poddomain.PodSpec{})
		if err == nil || !strings.Contains(err.Error(), "cannot determine sandbox name") {
			t.Errorf("err = %v, want missing sandbox name error", err)
		}
	})

	t.Run("invalid JSON fails", func(t *testing.T) {
		r := &fakeRunner{
			fn: func(_ context.Context, _ string, _ ...string) (string, string, error) {
				return "not-json", "", nil
			},
		}
		_, _, err := New(WithRunner(r)).Create(context.Background(), poddomain.PodSpec{Name: "a"})
		if err == nil || !strings.Contains(err.Error(), "parse json output") {
			t.Errorf("err = %v, want parse json error", err)
		}
	})

	t.Run("invalid sandbox ID from output rejected", func(t *testing.T) {
		r := &fakeRunner{
			fn: func(_ context.Context, _ string, _ ...string) (string, string, error) {
				return `{"name":"../escape"}`, "", nil
			},
		}
		_, _, err := New(WithRunner(r)).Create(context.Background(), poddomain.PodSpec{})
		if err == nil || !strings.Contains(err.Error(), "invalid instance id") {
			t.Errorf("err = %v, want invalid instance id error", err)
		}
	})
}

func TestLifecycle_StartStopDestroyConnectAndGatewayContext(t *testing.T) {
	r := &fakeRunner{
		fn: func(_ context.Context, _ string, args ...string) (string, string, error) {
			if containsSubcmd(args, "sandbox", "ssh-config") {
				return sampleSSHConfig, "", nil
			}
			return "", "", nil
		},
	}
	a := New(WithRunner(r))
	ctx := poddomain.WithOverrides(context.Background(), map[string]any{
		"openshell.gateway":          "eu-gw",
		"openshell.gateway_endpoint": "https://eu.gw:8443",
	})

	if _, err := a.Start(ctx, "agent-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := a.Stop(ctx, "agent-1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if _, err := a.Connect(ctx, "agent-1"); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := a.Destroy(ctx, "agent-1", poddomain.DestroyOpts{}); err != nil {
		t.Fatalf("Destroy: %v", err)
	}

	gw := []string{"--gateway", "eu-gw", "--gateway-endpoint", "https://eu.gw:8443"}
	wantCalls := [][]string{
		append(append([]string{}, gw...), "sandbox", "start", "agent-1"),
		append(append([]string{}, gw...), "sandbox", "ssh-config", "agent-1"),
		append(append([]string{}, gw...), "sandbox", "stop", "agent-1"),
		append(append([]string{}, gw...), "sandbox", "ssh-config", "agent-1"),
		append(append([]string{}, gw...), "sandbox", "delete", "agent-1"),
	}
	if len(r.calls) != len(wantCalls) {
		t.Fatalf("recorded %d calls, want %d: %+v", len(r.calls), len(wantCalls), r.calls)
	}
	for i, want := range wantCalls {
		if !reflect.DeepEqual(r.calls[i].args, want) {
			t.Errorf("call[%d] = %v, want %v", i, r.calls[i].args, want)
		}
	}
}

func TestLifecycle_InvalidSandboxIDRejected(t *testing.T) {
	r := &fakeRunner{}
	a := New(WithRunner(r))
	ctx := context.Background()

	for _, badID := range []string{"", "-flag", "../escape", "bad/id"} {
		if _, err := a.Start(ctx, badID); err == nil {
			t.Errorf("Start(%q): expected error", badID)
		}
		if err := a.Stop(ctx, badID); err == nil {
			t.Errorf("Stop(%q): expected error", badID)
		}
		if err := a.Destroy(ctx, badID, poddomain.DestroyOpts{}); err == nil {
			t.Errorf("Destroy(%q): expected error", badID)
		}
		if _, err := a.Connect(ctx, badID); err == nil {
			t.Errorf("Connect(%q): expected error", badID)
		}
	}
	if len(r.calls) != 0 {
		t.Errorf("invalid IDs invoked CLI: %+v", r.calls)
	}
}

func containsSubcmd(args []string, a, b string) bool {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == a && args[i+1] == b {
			return true
		}
	}
	return false
}
