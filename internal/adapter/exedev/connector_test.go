package exedev

import (
	"context"
	"io"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

// connFakeRunner records invocations and answers with canned
// output, keeping ssh(1)/scp(1) out of the suite.
type connFakeRunner struct {
	lastName string
	lastArgs []string
	stdout   string
	stderr   string
	err      error
}

func (f *connFakeRunner) Run(
	_ context.Context, name string, args ...string,
) (string, string, error) {
	f.lastName = name
	f.lastArgs = args
	return f.stdout, f.stderr, f.err
}

// connTestConfig is the shape the adapter hands newSSHConnector:
// direct SSH to the VM, account keys/agent resolving auth.
func connTestConfig() poddomain.SSHConfig {
	return poddomain.SSHConfig{
		Host: "myvm.exe.xyz",
		Port: 22,
		User: "exedev",
		// Empty KeyPath is the normal case: the account's SSH
		// keys / agent authenticate with zero config.
		KeyPath: "",
		// The pin connectorFor applies.
		KnownHostsFile: "/s/kh/exedev-myvm",
		HostKeyPolicy:  "accept-new",
		HostKeyAlias:   "exedev-myvm",
	}
}

// TestNewSSHConnectorFromConfig pins construction: the connector
// carries the exact coordinates it was built from, production
// collaborators wired.
func TestNewSSHConnectorFromConfig(t *testing.T) {
	conn := newSSHConnector(connTestConfig())

	cfg := conn.SSHConfig()
	if cfg == nil {
		t.Fatal("SSHConfig = nil")
	}
	if cfg.Host != "myvm.exe.xyz" {
		t.Errorf("Host = %q, want myvm.exe.xyz", cfg.Host)
	}
	if cfg.Port != 22 {
		t.Errorf("Port = %d, want 22", cfg.Port)
	}
	if cfg.User != "exedev" {
		t.Errorf("User = %q, want exedev", cfg.User)
	}
	if cfg.KeyPath != "" {
		t.Errorf("KeyPath = %q, want empty", cfg.KeyPath)
	}

	// SSHConfig hands out a copy; mutating it must not reach
	// the connector.
	cfg.Host = "mutated"
	if got := conn.SSHConfig().Host; got != "myvm.exe.xyz" {
		t.Errorf("Host after mutation = %q", got)
	}

	sc, ok := conn.(*sshConnector)
	if !ok {
		t.Fatalf("connector type = %T", conn)
	}
	if sc.run == nil {
		t.Error("runner not wired")
	}
	if sc.startForward == nil {
		t.Error("startForward not wired")
	}
}

// TestConnCanForward pins the capability the display stack gates
// on: `ssh -L` on the direct channel is a real local forward
// (measured 2026-08-24).
func TestConnCanForward(t *testing.T) {
	conn := newSSHConnector(connTestConfig())
	if !poddomain.CanForward(conn) {
		t.Error("CanForward = false; ssh -L forwards")
	}
	// A typed nil reaches the method; it must answer from a
	// constant, not receiver state.
	if !(*sshConnector)(nil).CanForward() {
		t.Error("CanForward(nil receiver) = false")
	}
}

// TestConnExecArgs pins the ssh invocation: direct to the VM,
// no -i when KeyPath is empty.
func TestConnExecArgs(t *testing.T) {
	f := &connFakeRunner{stdout: "ok"}
	conn := newSSHConnector(connTestConfig())
	conn.(*sshConnector).run = f

	out, _, err := conn.Exec(t.Context(), "uname -a")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if out != "ok" {
		t.Errorf("stdout = %q, want ok", out)
	}
	if f.lastName != "ssh" {
		t.Errorf("command = %q, want ssh", f.lastName)
	}
	want := []string{
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "UserKnownHostsFile=/s/kh/exedev-myvm",
		"-o", "HostKeyAlias=exedev-myvm",
		"-p", "22",
		"exedev@myvm.exe.xyz", "uname -a",
	}
	if got := strings.Join(f.lastArgs, " "); got !=
		strings.Join(want, " ") {
		t.Errorf("args = %q, want %q", got, want)
	}
}

// TestConnExecArgsWithKey pins -i insertion when a key path is
// set explicitly.
func TestConnExecArgsWithKey(t *testing.T) {
	cfg := connTestConfig()
	cfg.KeyPath = "/home/u/.ssh/id_ed25519"
	f := &connFakeRunner{}
	conn := newSSHConnector(cfg)
	conn.(*sshConnector).run = f

	if _, _, err := conn.Exec(
		t.Context(), "true",
	); err != nil {
		t.Fatalf("Exec: %v", err)
	}
	joined := strings.Join(f.lastArgs, " ")
	if !strings.Contains(
		joined, "-i /home/u/.ssh/id_ed25519",
	) {
		t.Errorf("args missing -i: %q", joined)
	}
}

// TestConnFileTransferArgs pins the scp invocations for both
// directions.
func TestConnFileTransferArgs(t *testing.T) {
	f := &connFakeRunner{}
	conn := newSSHConnector(connTestConfig())
	conn.(*sshConnector).run = f

	if err := conn.Upload(
		t.Context(), "/tmp/in", "/opt/out",
	); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if f.lastName != "scp" {
		t.Errorf("command = %q, want scp", f.lastName)
	}
	// The pin args are required: scp used to carry none, which
	// left host-key policy to the user's ssh config.
	pin := "-o StrictHostKeyChecking=accept-new " +
		"-o UserKnownHostsFile=/s/kh/exedev-myvm " +
		"-o HostKeyAlias=exedev-myvm "
	wantUp := pin + "-P 22 /tmp/in exedev@myvm.exe.xyz:/opt/out"
	if got := strings.Join(f.lastArgs, " "); got != wantUp {
		t.Errorf("upload args = %q, want %q", got, wantUp)
	}

	if err := conn.Download(
		t.Context(), "/opt/out", "/tmp/back",
	); err != nil {
		t.Fatalf("Download: %v", err)
	}
	wantDown := pin + "-P 22 exedev@myvm.exe.xyz:/opt/out /tmp/back"
	if got := strings.Join(f.lastArgs, " "); got != wantDown {
		t.Errorf("download args = %q, want %q", got, wantDown)
	}
}

// TestConnForwardArgs pins the Forward invocation, built on the
// 2026-08-24 live measurement that `ssh -L` on the direct channel
// carries traffic: plain ssh straight to the VM — never the
// `ssh exe.dev ssh <vm>` relay, never the https_url proxy — with
// the LOCAL end bound to 127.0.0.1 explicitly so the forwarded
// port never appears on the LAN.
func TestConnForwardArgs(t *testing.T) {
	conn := newSSHConnector(connTestConfig())
	sc := conn.(*sshConnector)

	var gotArgs []string
	sc.startForward = func(
		_ context.Context, args []string,
	) (io.Closer, error) {
		gotArgs = args
		return io.NopCloser(nil), nil
	}

	closer, err := conn.Forward(t.Context(), 8080, 80)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	defer closer.Close()

	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{
		"-p 22",
		"-o StrictHostKeyChecking=accept-new",
		"-o UserKnownHostsFile=/s/kh/exedev-myvm",
		"-o HostKeyAlias=exedev-myvm",
		"-o BatchMode=yes",
		"-o ExitOnForwardFailure=yes",
		"-L 127.0.0.1:8080:127.0.0.1:80",
		"-N exedev@myvm.exe.xyz",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("ssh args missing %q: %q",
				want, joined)
		}
	}
	// Empty KeyPath must not surface as a dangling -i.
	if strings.Contains(joined, "-i") {
		t.Errorf("unexpected -i with empty key: %q", joined)
	}
	// Direct channel only: the control-plane host must never
	// appear in the data path.
	for _, arg := range gotArgs {
		if arg == "exe.dev" ||
			strings.Contains(arg, "@exe.dev") {
			t.Errorf("relay through exe.dev: %q", gotArgs)
		}
	}
}

// TestConnForwardArgsWithKey pins -i insertion on the tunnel when
// a key path is set.
func TestConnForwardArgsWithKey(t *testing.T) {
	cfg := connTestConfig()
	cfg.KeyPath = "/home/u/.ssh/id_ed25519"
	conn := newSSHConnector(cfg)
	sc := conn.(*sshConnector)

	var gotArgs []string
	sc.startForward = func(
		_ context.Context, args []string,
	) (io.Closer, error) {
		gotArgs = args
		return io.NopCloser(nil), nil
	}

	closer, err := conn.Forward(t.Context(), 9000, 5900)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	defer closer.Close()

	joined := strings.Join(gotArgs, " ")
	if !strings.Contains(
		joined, "-i /home/u/.ssh/id_ed25519",
	) {
		t.Errorf("args missing -i: %q", joined)
	}
	if !strings.Contains(
		joined, "-L 127.0.0.1:9000:127.0.0.1:5900",
	) {
		t.Errorf("args missing -L spec: %q", joined)
	}
}
