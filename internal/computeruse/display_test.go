package computeruse

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh"
)

// fakeSSHClient records every remote command and replays canned
// output. Nothing here shells out or opens a socket: the recorded
// commands are the assertion surface, since the whole contract of the
// provisioner is which scripts it sends and when.
type fakeSSHClient struct {
	// Commands is every script passed to Exec, in order.
	Commands []string
	// ExecOut is consulted for the first substring it matches in the
	// script; the matching entry supplies output and error.
	Responses []fakeResponse
	// Fallback answers scripts no response matches.
	Fallback fakeResponse
}

type fakeResponse struct {
	Match string
	Out   string
	Err   error
}

func (f *fakeSSHClient) Connect(
	context.Context, *domain.Pod, *domain.SSHConfig, ssh.ConnectOptions,
) error {
	return nil
}

func (f *fakeSSHClient) Exec(
	_ context.Context,
	_ *domain.Pod,
	_ *domain.SSHConfig,
	cmd []string,
	_ ssh.ExecOptions,
) ([]byte, error) {
	script := strings.Join(cmd, " ")
	f.Commands = append(f.Commands, script)
	for _, r := range f.Responses {
		if strings.Contains(script, r.Match) {
			return []byte(r.Out), r.Err
		}
	}
	return []byte(f.Fallback.Out), f.Fallback.Err
}

// ExecConn is the domain.Connector shape: the provisioner reaches the
// pod through its Connector now, so the same fake answers both.
func (f *fakeSSHClient) ExecConn(
	_ context.Context, script string,
) (string, string, error) {
	f.Commands = append(f.Commands, script)
	for _, r := range f.Responses {
		if strings.Contains(script, r.Match) {
			return r.Out, "", r.Err
		}
	}
	return f.Fallback.Out, "", f.Fallback.Err
}

// connFake adapts fakeSSHClient onto domain.Connector.
type connFake struct{ f *fakeSSHClient }

func (c connFake) Exec(
	ctx context.Context, script string,
) (string, string, error) {
	return c.f.ExecConn(ctx, script)
}

func (connFake) Upload(context.Context, string, string) error {
	return nil
}

func (connFake) Download(context.Context, string, string) error {
	return nil
}

func (connFake) Close() error { return nil }

func (connFake) SSHConfig() *domain.SSHConfig { return nil }

func (connFake) Forward(
	context.Context, int, int,
) (io.Closer, error) {
	return io.NopCloser(strings.NewReader("")), nil
}

func (connFake) CanForward() bool { return true }

// countCommands reports how many recorded scripts contain substr.
func (f *fakeSSHClient) countCommands(substr string) int {
	n := 0
	for _, c := range f.Commands {
		if strings.Contains(c, substr) {
			n++
		}
	}
	return n
}

func testPod() *domain.Pod {
	return &domain.Pod{ID: "pod-1", Name: "my-rig"}
}

// errProbe stands in for "the health probe exited non-zero", which is
// how a pod with no stack answers.
var errProbe = errors.New("exit status 1")

// noStack answers every script as though nothing is running on a pod
// that carries both backends: the health probe fails, the binary probe
// reports everything present, everything else succeeds.
//
// The health probe is matched on the marker read rather than on
// xdpyinfo, because the x11vnc start script also runs xdpyinfo while
// waiting for Xvfb to come up.
func noStack() []fakeResponse {
	return append(
		[]fakeResponse{{Match: "read -r d v w", Err: errProbe}},
		hasBinaries(allBinaries()...)...)
}

// allBinaries is every executable any backend needs.
func allBinaries() []string {
	var names []string
	for _, b := range backends() {
		names = append(names, requiredBinaries(b)...)
	}
	return names
}

// hasBinaries answers the `command -v` probe as though the pod carries
// exactly the named executables. It echoes them back the way the real
// probe script does.
// hasBinaries answers the preflight probe with the given names.
//
// It matches on probeMarker rather than "command -v": start scripts
// resolve the noVNC bridge with their own `command -v`, so matching on
// that phrase would intercept them too and starve the responses that
// are meant to answer them.
func hasBinaries(names ...string) []fakeResponse {
	return []fakeResponse{{
		Match: probeMarker,
		Out:   strings.Join(names, "\n") + "\n",
	}}
}

func TestEnsureProvisionsFreshStack(t *testing.T) {
	client := &fakeSSHClient{Responses: noStack()}
	p := NewProvisioner(client)

	stack, err := p.Ensure(context.Background(), testPod(), connFake{f: client})
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}

	if stack.Display != DefaultDisplay {
		t.Errorf("Display = %d, want %d",
			stack.Display, DefaultDisplay)
	}
	if want := VNCBasePort + DefaultDisplay; stack.VNCPort != want {
		t.Errorf("VNCPort = %d, want %d", stack.VNCPort, want)
	}
	if stack.WebPort != DefaultWebPort {
		t.Errorf("WebPort = %d, want %d",
			stack.WebPort, DefaultWebPort)
	}
	if stack.Reused {
		t.Error("Reused = true on a fresh provision, want false")
	}
	if n := client.countCommands("Xvnc :"); n != 1 {
		t.Errorf("Xvnc start commands = %d, want 1", n)
	}
}

func TestEnsureHonoursOptions(t *testing.T) {
	client := &fakeSSHClient{Responses: noStack()}
	p := &Provisioner{
		Options: StackOptions{
			Display:  7,
			Geometry: "1920x1080",
			Depth:    16,
			WebPort:  6900,
		},
	}

	stack, err := p.Ensure(context.Background(), testPod(), connFake{f: client})
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if stack.Display != 7 {
		t.Errorf("Display = %d, want 7", stack.Display)
	}
	if stack.VNCPort != VNCBasePort+7 {
		t.Errorf("VNCPort = %d, want %d",
			stack.VNCPort, VNCBasePort+7)
	}
	if stack.WebPort != 6900 {
		t.Errorf("WebPort = %d, want 6900", stack.WebPort)
	}

	start, err := findCommand(client, "Xvnc :")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Xvnc :7", "-geometry 1920x1080", "-depth 16",
		"-rfbport 5907", "--listen localhost:6900",
	} {
		if !strings.Contains(start, want) {
			t.Errorf("start script missing %q:\n%s", want, start)
		}
	}
}

// TestEnsureReusesLiveStack is US-0123 scenario 2: a repeat start must
// re-forward onto the running stack, never start a second Xvnc.
func TestEnsureReusesLiveStack(t *testing.T) {
	client := &fakeSSHClient{Responses: []fakeResponse{
		{Match: "xdpyinfo", Out: "1 5901 6080\n"},
	}}
	p := NewProvisioner(client)

	stack, err := p.Ensure(context.Background(), testPod(), connFake{f: client})
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !stack.Reused {
		t.Error("Reused = false on a live stack, want true")
	}
	if stack.Display != 1 || stack.VNCPort != 5901 ||
		stack.WebPort != 6080 {
		t.Errorf("stack = %+v, want the live 1/5901/6080", stack)
	}
	if n := client.countCommands("Xvnc :"); n != 0 {
		t.Errorf("Xvnc start commands = %d on reuse, want 0", n)
	}
}

// TestEnsureTwiceStartsOneXvnc drives the idempotence requirement end
// to end: the first call provisions, the second finds that stack live
// and leaves it alone.
func TestEnsureTwiceStartsOneXvnc(t *testing.T) {
	client := &fakeSSHClient{Responses: noStack()}
	p := NewProvisioner(client)

	first, err := p.Ensure(context.Background(), testPod(), connFake{f: client})
	if err != nil {
		t.Fatalf("first Ensure: %v", err)
	}

	// The stack the first call started now answers the probe.
	client.Responses = []fakeResponse{{
		Match: "xdpyinfo",
		Out:   "1 5901 6080\n",
	}}

	second, err := p.Ensure(context.Background(), testPod(), connFake{f: client})
	if err != nil {
		t.Fatalf("second Ensure: %v", err)
	}

	if second.Reused != true {
		t.Error("second Ensure did not report reuse")
	}
	if second.Display != first.Display ||
		second.VNCPort != first.VNCPort ||
		second.WebPort != first.WebPort {
		t.Errorf("second stack %+v differs from first %+v",
			second, first)
	}
	if n := client.countCommands("Xvnc :"); n != 1 {
		t.Errorf("Xvnc start commands across two Ensures = %d, want 1",
			n)
	}
}

func TestEnsureStartFailureIsAnError(t *testing.T) {
	client := &fakeSSHClient{Responses: append(
		noStack(),
		fakeResponse{
			Match: "Xvnc :",
			Err:   errors.New("Xvnc: no display devices"),
		},
	)}
	p := NewProvisioner(client)

	if _, err := p.Ensure(
		context.Background(), testPod(), connFake{f: client},
	); err == nil {
		t.Fatal("Ensure succeeded despite a failed start")
	} else if !strings.Contains(err.Error(), "my-rig") {
		t.Errorf("error does not name the pod: %v", err)
	}
}

func TestEnsureRejectsMissingInputs(t *testing.T) {
	tests := []struct {
		name string
		prov *Provisioner
		pod  *domain.Pod
	}{
		{"nil provisioner", nil, testPod()},
		{"nil transport", &Provisioner{}, testPod()},
		{
			"nil pod",
			NewProvisioner(&fakeSSHClient{}),
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.prov.Ensure(
				context.Background(), tt.pod, nil,
			); err == nil {
				t.Error("Ensure succeeded, want an error")
			}
			if _, _, err := tt.prov.Health(
				context.Background(), tt.pod, nil,
			); err == nil {
				t.Error("Health succeeded, want an error")
			}
			if err := tt.prov.Teardown(
				context.Background(), tt.pod, nil,
			); err == nil {
				t.Error("Teardown succeeded, want an error")
			}
		})
	}
}

func TestHealth(t *testing.T) {
	tests := []struct {
		name      string
		resp      fakeResponse
		wantOK    bool
		wantStack Stack
	}{
		{
			name:      "live stack",
			resp:      fakeResponse{Match: "xdpyinfo", Out: "2 5902 6081\n"},
			wantOK:    true,
			wantStack: Stack{Display: 2, VNCPort: 5902, WebPort: 6081},
		},
		{
			name:   "no marker at all",
			resp:   fakeResponse{Match: "xdpyinfo", Err: errProbe},
			wantOK: false,
		},
		{
			// The probe runs xdpyinfo against the display the
			// marker names, so a marker left by a dead Xvnc
			// exits non-zero and must read as "no stack".
			name:   "stale marker, dead Xvnc",
			resp:   fakeResponse{Match: "xdpyinfo", Err: errProbe},
			wantOK: false,
		},
		{
			name:   "truncated probe output",
			resp:   fakeResponse{Match: "xdpyinfo", Out: "1 5901\n"},
			wantOK: false,
		},
		{
			name:   "non-numeric probe output",
			resp:   fakeResponse{Match: "xdpyinfo", Out: "x y z\n"},
			wantOK: false,
		},
		{
			name: "motd noise before the marker",
			resp: fakeResponse{
				Match: "xdpyinfo",
				Out:   "Welcome to the pod\n1 5901 6080\n",
			},
			wantOK:    true,
			wantStack: Stack{Display: 1, VNCPort: 5901, WebPort: 6080},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &fakeSSHClient{
				Responses: []fakeResponse{tt.resp},
			}
			p := NewProvisioner(client)

			stack, ok, err := p.Health(
				context.Background(), testPod(), connFake{f: client})
			if err != nil {
				t.Fatalf("Health: %v", err)
			}
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if ok && stack != tt.wantStack {
				t.Errorf("stack = %+v, want %+v",
					stack, tt.wantStack)
			}
		})
	}
}

// TestHealthProbesTheDisplayNamedByTheMarker pins the guard that makes
// the stale-marker case work: reading the marker alone is not enough,
// the probe must check the display it names is answering.
func TestHealthProbesTheDisplayNamedByTheMarker(t *testing.T) {
	client := &fakeSSHClient{Responses: noStack()}
	p := NewProvisioner(client)

	if _, _, err := p.Health(
		context.Background(), testPod(), connFake{f: client},
	); err != nil {
		t.Fatalf("Health: %v", err)
	}

	probe := client.Commands[0]
	if !strings.Contains(probe, "read -r d v w < "+MarkerFile) {
		t.Errorf("probe does not read the marker:\n%s", probe)
	}
	if !strings.Contains(probe, `xdpyinfo -display ":$d"`) {
		t.Errorf(
			"probe does not test the display it read:\n%s", probe)
	}
}

func TestTeardownStopsTheStack(t *testing.T) {
	client := &fakeSSHClient{}
	p := NewProvisioner(client)

	if err := p.Teardown(
		context.Background(), testPod(), connFake{f: client},
	); err != nil {
		t.Fatalf("Teardown: %v", err)
	}
	if len(client.Commands) != 1 {
		t.Fatalf("commands = %d, want 1", len(client.Commands))
	}

	// Teardown must reap whichever backend started the stack — and it
	// does not know which, so it reaps every pid file any backend
	// records. A pod restarted under a different backend still has to
	// converge on "nothing running".
	stop := client.Commands[0]
	want := []string{"vncserver -kill :1", "rm -f " + MarkerFile}
	for _, f := range stackPIDFiles {
		want = append(want, f)
	}
	for _, w := range want {
		if !strings.Contains(stop, w) {
			t.Errorf("stop script missing %q:\n%s", w, stop)
		}
	}
	for _, f := range []string{"xvnc.pid", "xvfb.pid", "x11vnc.pid"} {
		if !strings.Contains(stop, f) {
			t.Errorf("stop script does not reap %s:\n%s", f, stop)
		}
	}
}

// TestTeardownConvergesWhenNothingRuns is the "safe to call twice"
// half: every step tolerates absence, so a teardown against an empty
// pod succeeds rather than reporting a failure the user cannot act on.
func TestTeardownConvergesWhenNothingRuns(t *testing.T) {
	client := &fakeSSHClient{}
	p := NewProvisioner(client)
	ctx := context.Background()

	if err := p.Teardown(ctx, testPod(), connFake{f: client}); err != nil {
		t.Fatalf("first Teardown: %v", err)
	}
	if err := p.Teardown(ctx, testPod(), connFake{f: client}); err != nil {
		t.Fatalf("second Teardown: %v", err)
	}

	stop := client.Commands[0]
	if !strings.Contains(stop, "|| true") {
		t.Errorf("stop script does not tolerate absence:\n%s", stop)
	}
	if strings.Contains(stop, "set -e") {
		t.Errorf(
			"stop script aborts on the first absent pid:\n%s", stop)
	}
}

func TestTeardownSurfacesFailure(t *testing.T) {
	client := &fakeSSHClient{
		Fallback: fakeResponse{Err: errors.New("connection refused")},
	}
	p := NewProvisioner(client)

	err := p.Teardown(context.Background(), testPod(), connFake{f: client})
	if err == nil {
		t.Fatal("Teardown succeeded despite a transport failure")
	}
	if !strings.Contains(err.Error(), "my-rig") {
		t.Errorf("error does not name the pod: %v", err)
	}
}

// findCommand returns the first recorded script containing substr.
func findCommand(f *fakeSSHClient, substr string) (string, error) {
	for _, c := range f.Commands {
		if strings.Contains(c, substr) {
			return c, nil
		}
	}
	return "", errors.New("no recorded command containing " + substr)
}

// The framebuffer is only useful to something that draws on it, and a
// pod-side process finds it through DISPLAY. The start script exports
// the value the Stack itself reports, so the one place that hands out
// a DISPLAY and the one place that sets it cannot drift apart
// (US-0121 scenario 5).
func TestStartScriptExportsTheStackDisplay(t *testing.T) {
	for _, display := range []int{1, 7} {
		stack := Stack{
			Display: display,
			VNCPort: VNCBasePort + display,
			WebPort: DefaultWebPort,
		}
		// The Stack is the authority on which display the viewer
		// was told about. Exporting opts.Display instead would
		// drift the moment the two disagree, so pin them apart.
		opts := StackOptions{Display: display + 1}.resolve()
		want := "export DISPLAY=" + stack.DisplayEnv()
		for _, b := range backends() {
			script := b.start(opts, stack)
			if !strings.Contains(script, want) {
				t.Errorf("%s display %d: script missing %q:\n%s",
					b.name(), display, want, script)
			}
		}
	}
}
