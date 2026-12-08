package openshell

import (
	"context"
	"io"
	"strings"
	"testing"

	"hop.top/pod/internal/computeruse"
	poddomain "hop.top/pod/internal/domain"
	podruntime "hop.top/pod/internal/runtime"
)

func TestMockedLifecycle_BridgeSSHAndComputerUseTunnel(t *testing.T) {
	pinFile(t, "sbx-e2e")
	ctx := context.Background()

	var fwdArgs []string
	r := &fakeRunner{
		fn: func(_ context.Context, _ string, args ...string) (string, string, error) {
			switch {
			case containsSubcmd(args, "sandbox", "create"):
				return `{"id":"uuid-99","name":"sbx-e2e","phase":"Ready"}`, "", nil
			case containsSubcmd(args, "sandbox", "ssh-config"):
				return `Host openshell-sbx-e2e
    User sandbox
    ProxyCommand openshell ssh-proxy --name sbx-e2e
    StrictHostKeyChecking no
    UserKnownHostsFile /dev/null
`, "", nil
			case containsSubcmd(args, "sandbox", "exec"):
				return "ok\n", "", nil
			default:
				return "", "", nil
			}
		},
	}

	a := New(
		WithRunner(r),
		WithForwardStarter(func(_ context.Context, _ string, args ...string) (io.Closer, error) {
			fwdArgs = append([]string(nil), args...)
			return io.NopCloser(nil), nil
		}),
	)

	pod, conn, err := a.Create(ctx, poddomain.PodSpec{
		Provider: poddomain.ProviderOpenShell,
		Name:     "sbx-e2e",
		CPU:      2,
		RAM:      4,
		Overrides: map[string]any{
			"openshell.cedar_policy": "permit(principal, action, resource);",
			"openshell.providers":    "github,openai",
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.ID != "sbx-e2e" {
		t.Fatalf("pod.ID = %q, want sbx-e2e", pod.ID)
	}

	// Computer-use tunnelling gate.
	if !computeruse.CanTunnel(conn) {
		t.Fatal("computeruse.CanTunnel(conn) = false, want true")
	}

	// Supervisor SSH bridge args check.
	sshCfg := conn.SSHConfig()
	if sshCfg == nil {
		t.Fatal("expected non-nil SSHConfig")
	}
	bridgeArgs := strings.Join(
		podruntime.BridgeSSHArgs(sshCfg, "/tmp/pod-ctrl.sock", "hsd bridge"),
		" ",
	)
	for _, want := range []string{
		"StrictHostKeyChecking=accept-new",
		"HostKeyAlias=openshell-sbx-e2e",
		"UserKnownHostsFile=" + sshCfg.KnownHostsFile,
		"ProxyCommand=openshell ssh-proxy --name sbx-e2e",
		"sandbox@openshell-sbx-e2e",
		"hsd bridge",
	} {
		if !strings.Contains(bridgeArgs, want) {
			t.Errorf("BridgeSSHArgs missing %q:\n  %s", want, bridgeArgs)
		}
	}
	if strings.Contains(bridgeArgs, "StrictHostKeyChecking=no") ||
		strings.Contains(bridgeArgs, "/dev/null") {
		t.Errorf("BridgeSSHArgs leaked lax host-key options:\n  %s", bridgeArgs)
	}

	// Exec, Upload, Download, Forward.
	if out, _, err := conn.Exec(ctx, "echo ok"); err != nil || out != "ok\n" {
		t.Fatalf("Exec = (%q, %v)", out, err)
	}
	if err := conn.Upload(ctx, "/local/a", "/remote/a"); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if err := conn.Download(ctx, "/remote/a", "/local/b"); err != nil {
		t.Fatalf("Download: %v", err)
	}
	closer, err := conn.Forward(ctx, 16080, 6080)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	_ = closer.Close()
	if !strings.Contains(strings.Join(fwdArgs, " "), "127.0.0.1:16080") {
		t.Errorf("Forward did not bind loopback: %v", fwdArgs)
	}

	// Stop -> Start -> Connect -> Destroy.
	if err := a.Stop(ctx, pod.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if _, err := a.Start(ctx, pod.ID); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := a.Connect(ctx, pod.ID); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := a.Destroy(ctx, pod.ID, poddomain.DestroyOpts{}); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}
