package computeruse

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh"
)

// Remote paths the stack reports itself through. The marker file is
// how a later invocation learns a stack is already up and on which
// display, without parsing process tables.
const (
	// StateDir is where the pod-side stack records itself. It
	// mirrors the display.json the usp daemon keeps per session
	// (docs/api/sessions.md).
	StateDir = "$HOME/.local/state/pod/computer-use"
	// MarkerFile holds "display vnc_port web_port" for the running
	// stack. Absent or stale means no stack.
	MarkerFile = StateDir + "/display"
)

// StackOptions tunes stack provisioning. The zero value is valid and
// yields the package defaults.
type StackOptions struct {
	// Display pins the X display number. Zero picks
	// DefaultDisplay.
	Display int
	// Geometry is the framebuffer size, e.g. "1920x1080". Empty
	// picks DefaultGeometry.
	Geometry string
	// Depth is the colour depth. Zero picks DefaultDepth.
	Depth int
	// WebPort is the pod-local noVNC port. Zero picks
	// DefaultWebPort.
	WebPort int
}

func (o StackOptions) resolve() StackOptions {
	if o.Display == 0 {
		o.Display = DefaultDisplay
	}
	if o.Geometry == "" {
		o.Geometry = DefaultGeometry
	}
	if o.Depth == 0 {
		o.Depth = DefaultDepth
	}
	if o.WebPort == 0 {
		o.WebPort = DefaultWebPort
	}
	return o
}

// Provisioner brings the display stack up and down on a pod over SSH.
//
// Every remote command runs through SSHClient.Exec, so the package
// never shells out itself and tests substitute a fake client.
type Provisioner struct {
	// Client executes commands on the pod. Required.
	Client ssh.SSHClient
	// Options tunes display number, geometry, and noVNC port.
	Options StackOptions
}

// NewProvisioner returns a Provisioner with default stack options.
func NewProvisioner(client ssh.SSHClient) *Provisioner {
	return &Provisioner{Client: client}
}

// Ensure brings a display stack up on the pod and returns it.
//
// Ensure is idempotent, which US-0123 makes a hard requirement rather
// than a nicety: a repeat `pod start` must re-forward onto the running
// stack, never start a second Xvnc on top of the first. So Ensure
// health-checks first and returns the live stack with Reused set when
// it finds one — no Xvnc command is issued in that case.
func (p *Provisioner) Ensure(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
) (Stack, error) {
	if p == nil || p.Client == nil {
		return Stack{}, fmt.Errorf(
			"computer-use: no ssh client configured")
	}
	if pod == nil {
		return Stack{}, fmt.Errorf("computer-use: nil pod")
	}

	if live, ok, err := p.Health(ctx, pod, conn); err != nil {
		return Stack{}, err
	} else if ok {
		live.Reused = true
		return live, nil
	}

	opts := p.Options.resolve()
	stack := Stack{
		Display: opts.Display,
		VNCPort: VNCBasePort + opts.Display,
		WebPort: opts.WebPort,
	}

	script := startScript(opts, stack)
	if _, err := p.exec(ctx, pod, conn, script); err != nil {
		return Stack{}, fmt.Errorf(
			"computer-use: start display stack on pod %q: %w",
			pod.Name, err)
	}
	return stack, nil
}

// Health reports whether a stack is live on the pod and, if so, which
// display and ports it occupies. A pod with no stack is not an error:
// ok is false and err is nil.
func (p *Provisioner) Health(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
) (Stack, bool, error) {
	if p == nil || p.Client == nil {
		return Stack{}, false, fmt.Errorf(
			"computer-use: no ssh client configured")
	}
	if pod == nil {
		return Stack{}, false, fmt.Errorf("computer-use: nil pod")
	}

	out, err := p.exec(ctx, pod, conn, healthScript())
	if err != nil {
		// A failed probe is an absent stack, not a broken pod:
		// the script exits non-zero precisely when nothing is
		// listening. Callers that need the distinction get it
		// from Ensure, which surfaces start failures.
		return Stack{}, false, nil
	}
	return parseHealth(string(out))
}

// Teardown stops the stack on the pod and clears its marker. It is
// safe to call when nothing is running.
func (p *Provisioner) Teardown(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
) error {
	if p == nil || p.Client == nil {
		return fmt.Errorf("computer-use: no ssh client configured")
	}
	if pod == nil {
		return fmt.Errorf("computer-use: nil pod")
	}

	opts := p.Options.resolve()
	if _, err := p.exec(
		ctx, pod, conn, stopScript(opts),
	); err != nil {
		return fmt.Errorf(
			"computer-use: stop display stack on pod %q: %w",
			pod.Name, err)
	}
	return nil
}

func (p *Provisioner) exec(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
	script string,
) ([]byte, error) {
	return p.Client.Exec(
		ctx, pod, conn, []string{script}, ssh.ExecOptions{},
	)
}

// startScript renders the remote command that brings the stack up.
//
// Xvnc carries the framebuffer and the RFB server in one process, so
// there is no Xvfb to pair it with — the ADR rejects the x11vnc route
// outright.
//
// View-only is enforced by the server, and by the right knob. TigerVNC
// has no -ViewOnly parameter; the rfbauth file's *first* entry is the
// full-control password and a view-only password is only ever an
// optional second entry, so no arrangement of that file can by itself
// deny a client input. -AcceptKeyEvents=0 -AcceptPointerEvents=0 is
// what actually makes the server drop key and pointer events, and no
// client-side toggle can undo it. The password is then purely a
// connection gate, which is why it is generated fresh per start and
// never has to be shown to anyone: the viewer reaches the port only
// through the owner's own SSH forward.
//
// -localhost yes on both Xvnc and the noVNC proxy is the no-public-
// ports rule made mechanical: neither socket is reachable off the pod,
// so the SSH forward is the only route in.
func startScript(opts StackOptions, stack Stack) string {
	return strings.Join([]string{
		"set -e",
		"mkdir -p " + StateDir,
		// Fresh random connection password per start, fed to
		// vncpasswd as text on stdin — the only input it reads.
		// Nothing is hardcoded, so the credential is never
		// predictable from the source.
		fmt.Sprintf(
			"head -c 18 /dev/urandom | base64 | cut -c1-8 | "+
				"vncpasswd -f > %s/passwd",
			StateDir),
		"chmod 600 " + StateDir + "/passwd",
		fmt.Sprintf(
			"Xvnc :%d -geometry %s -depth %d -rfbport %d "+
				"-localhost yes -SecurityTypes VncAuth "+
				"-rfbauth %s/passwd "+
				"-AcceptKeyEvents=0 -AcceptPointerEvents=0 "+
				"-AlwaysShared=0 > %s/xvnc.log 2>&1 &",
			opts.Display, opts.Geometry, opts.Depth,
			stack.VNCPort, StateDir, StateDir),
		fmt.Sprintf("echo $! > %s/xvnc.pid", StateDir),
		// noVNC fronts the RFB port for the browser, also bound
		// to loopback.
		fmt.Sprintf(
			"novnc_proxy --vnc localhost:%d --listen localhost:%d "+
				"> %s/novnc.log 2>&1 &",
			stack.VNCPort, stack.WebPort, StateDir),
		fmt.Sprintf("echo $! > %s/novnc.pid", StateDir),
		fmt.Sprintf(
			"printf '%%s %%s %%s\\n' %d %d %d > %s",
			opts.Display, stack.VNCPort, stack.WebPort,
			MarkerFile),
		// The framebuffer is only useful to something that draws on
		// it, and DISPLAY is how a pod-side process finds it. The
		// value comes from the stack itself rather than being
		// re-formatted here, so the export and anything else that
		// hands out a DISPLAY cannot drift apart.
		"export DISPLAY=" + stack.DisplayEnv(),
	}, "; ")
}

// healthScript prints the marker only when the display it names is
// actually answering. A marker left behind by a dead Xvnc must read as
// "no stack" — otherwise Ensure would reuse a stack that is not there
// and hand back a port nothing is listening on.
func healthScript() string {
	return strings.Join([]string{
		"set -e",
		"read -r d v w < " + MarkerFile,
		`xdpyinfo -display ":$d" > /dev/null 2>&1`,
		`printf '%s %s %s\n' "$d" "$v" "$w"`,
	}, "; ")
}

// stopScript kills the stack and removes the marker. Every step
// tolerates absence: teardown must converge on "nothing running"
// whether or not anything was.
func stopScript(opts StackOptions) string {
	return strings.Join([]string{
		fmt.Sprintf(
			"[ -f %s/novnc.pid ] && kill \"$(cat %s/novnc.pid)\" "+
				"2>/dev/null || true",
			StateDir, StateDir),
		fmt.Sprintf(
			"[ -f %s/xvnc.pid ] && kill \"$(cat %s/xvnc.pid)\" "+
				"2>/dev/null || true",
			StateDir, StateDir),
		fmt.Sprintf(
			"vncserver -kill :%d > /dev/null 2>&1 || true",
			opts.Display),
		fmt.Sprintf(
			"rm -f %s %s/xvnc.pid %s/novnc.pid",
			MarkerFile, StateDir, StateDir),
	}, "; ")
}

// parseHealth reads "display vnc_port web_port" off the probe output.
func parseHealth(out string) (Stack, bool, error) {
	fields := strings.Fields(strings.TrimSpace(out))
	if len(fields) < 3 {
		return Stack{}, false, nil
	}
	// Take the last three fields: shell noise ahead of the marker
	// line (motd, warnings) must not shift the parse.
	fields = fields[len(fields)-3:]

	nums := make([]int, 3)
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			return Stack{}, false, nil
		}
		nums[i] = n
	}
	if nums[0] < 0 || nums[1] <= 0 || nums[2] <= 0 {
		return Stack{}, false, nil
	}
	return Stack{
		Display: nums[0],
		VNCPort: nums[1],
		WebPort: nums[2],
	}, true, nil
}
