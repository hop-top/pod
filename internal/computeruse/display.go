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

	// SecretFile holds the connection password in plaintext, mode
	// 600 beside the rfbauth blob it was derived from.
	//
	// Xvnc offers only VncAuth, so a client must present a password;
	// keeping the plaintext nowhere meant the pod's own owner met a
	// prompt with nothing to type. It stays on the pod, readable
	// only by the pod user, and reaches the browser through the URL
	// the owner already had to be able to open.
	SecretFile = StateDir + "/secret"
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
	// Backend pins the RFB server. Empty means BackendAuto, which
	// probes the pod and picks whichever it has — the right default,
	// because which server an image carries is a property of the
	// image rather than of pod.
	Backend Backend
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
	if o.Backend == "" {
		o.Backend = BackendAuto
	}
	return o
}

// Provisioner brings the display stack up and down on a pod.
//
// Every remote command runs through domain.Connector.Exec, not
// ssh.SSHClient, for the reason DisplayRunner already records: a
// docker pod reaches its shell through `docker exec` and has a nil
// SSHConfig. Reaching for SSH directly dereferenced that nil and
// killed `pod start`, `pod stop`, and `pod destroy` outright, which
// is the same mistake ADR-014 records for the tunnelling gate — the
// question is whether a transport reaches the pod, never whether it
// speaks SSH.
type Provisioner struct {
	// Options tunes display number, geometry, and noVNC port.
	Options StackOptions
}

// NewProvisioner returns a Provisioner with default stack options.
//
// The parameter is ignored and kept only so existing call sites
// compile unchanged; the transport now arrives per call as the pod's
// Connector.
func NewProvisioner(ssh.SSHClient) *Provisioner {
	return &Provisioner{}
}

// Ensure brings a display stack up on the pod and returns it.
//
// Ensure is idempotent, which US-0123 makes a hard requirement rather
// than a nicety: a repeat `pod start` must re-forward onto the running
// stack, never start a second RFB server on top of the first. So
// Ensure health-checks first and returns the live stack with Reused
// set when it finds one — neither the backend probe nor any start
// command is issued in that case.
func (p *Provisioner) Ensure(
	ctx context.Context,
	pod *domain.Pod,
	conn domain.Connector,
) (Stack, error) {
	if p == nil {
		return Stack{}, fmt.Errorf(
			"computer-use: no provisioner configured")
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

	backend, err := p.selectBackend(ctx, pod, conn, opts.Backend)
	if err != nil {
		return Stack{}, err
	}

	stack := Stack{
		Display: opts.Display,
		VNCPort: VNCBasePort + opts.Display,
		WebPort: opts.WebPort,
	}

	script := backend.start(opts, stack)
	if _, err := p.exec(ctx, pod, conn, script); err != nil {
		return Stack{}, fmt.Errorf(
			"computer-use: start display stack on pod %q: %w",
			pod.Name, err)
	}

	// Read the stack back rather than returning the one built here.
	// The connection password is generated ON the pod, so it exists
	// in no local value: returning the local Stack left Secret empty
	// on exactly the path a first `pod start` takes, and the view URL
	// silently fell back to prompting for a password the user cannot
	// read. A probe that will not answer is not fatal — the stack did
	// start — so the locally-known ports stand in.
	if live, ok, herr := p.Health(ctx, pod, conn); herr == nil && ok {
		return live, nil
	}
	return stack, nil
}

// selectBackend resolves opts.Backend against what the pod actually
// has, and refuses before issuing any start command when it has
// nothing usable.
//
// This preflight is the point of binaries(): without it a pod image
// lacking TigerVNC dies on a raw "Xvnc: command not found" from the
// shell, with no indication of which package to install. With it, the
// failure is a structured envelope naming the missing executables and
// the packages that carry them.
func (p *Provisioner) selectBackend(
	ctx context.Context,
	pod *domain.Pod,
	conn domain.Connector,
	want Backend,
) (displayBackend, error) {
	candidates := backends()
	if want != BackendAuto {
		only, err := backendFor(want)
		if err != nil {
			return nil, err
		}
		candidates = []displayBackend{only}
	}

	have, err := p.probe(ctx, pod, conn, candidates)
	if err != nil {
		return nil, err
	}

	for _, b := range candidates {
		if len(missingBinaries(have, requiredBinaries(b))) == 0 {
			return b, nil
		}
	}

	// A pinned backend can say exactly what is missing; auto has to
	// report every candidate, since the user picks which to install.
	if want != BackendAuto {
		b := candidates[0]
		return nil, errMissingBinaries(
			pod.Name, want,
			missingBinaries(have, requiredBinaries(b)))
	}
	return nil, errNoBackend(pod.Name, candidates)
}

// probe asks the pod, in one round trip, which of the executables any
// candidate backend needs are present.
//
// A failed probe means an unusable pod rather than an absent binary —
// probeScript swallows every individual lookup, so the only way it
// exits non-zero is the transport itself failing.
func (p *Provisioner) probe(
	ctx context.Context,
	pod *domain.Pod,
	conn domain.Connector,
	candidates []displayBackend,
) (map[string]bool, error) {
	var names []string
	seen := make(map[string]bool)
	for _, b := range candidates {
		for _, n := range requiredBinaries(b) {
			if !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}

	out, err := p.exec(ctx, pod, conn, probeScript(names))
	if err != nil {
		return nil, fmt.Errorf(
			"computer-use: probe display backends on pod %q: %w",
			pod.Name, err)
	}
	return parseProbe(string(out), names), nil
}

// Health reports whether a stack is live on the pod and, if so, which
// display and ports it occupies. A pod with no stack is not an error:
// ok is false and err is nil.
func (p *Provisioner) Health(
	ctx context.Context,
	pod *domain.Pod,
	conn domain.Connector,
) (Stack, bool, error) {
	if p == nil {
		return Stack{}, false, fmt.Errorf(
			"computer-use: no provisioner configured")
	}
	if pod == nil {
		return Stack{}, false, fmt.Errorf("computer-use: nil pod")
	}
	// A missing transport is not an absent stack. The probe below
	// reads any failure as "nothing is listening", which is right
	// for a pod that answered and wrong for one that cannot be
	// reached at all — that difference has to survive as an error.
	if conn == nil {
		return Stack{}, false, fmt.Errorf(
			"computer-use: pod %q has no transport to run the "+
				"display stack on", pod.Name)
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
	conn domain.Connector,
) error {
	if p == nil {
		return fmt.Errorf("computer-use: no provisioner configured")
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

// exec runs one script on the pod through its Connector.
//
// A nil transport is refused rather than dereferenced: it is the one
// shape that cannot reach the pod at all, and the panic it used to
// cause reached the user as a stack trace instead of an envelope.
func (p *Provisioner) exec(
	ctx context.Context,
	pod *domain.Pod,
	conn domain.Connector,
	script string,
) ([]byte, error) {
	if conn == nil {
		return nil, fmt.Errorf(
			"computer-use: pod %q has no transport to run the "+
				"display stack on", pod.Name)
	}
	stdout, _, err := conn.Exec(ctx, script)
	return []byte(stdout), err
}

// healthScript prints the marker only when the display it names is
// actually answering. A marker left behind by a dead server must read
// as "no stack" — otherwise Ensure would reuse a stack that is not
// there and hand back a port nothing is listening on.
//
// It is shared by every backend, and deliberately so: xdpyinfo asks
// the display whether it answers, which is true of a framebuffer
// whether Xvnc or Xvfb created it. Nothing here names a server.
func healthScript() string {
	return strings.Join([]string{
		"set -e",
		"read -r d v w < " + MarkerFile,
		`xdpyinfo -display ":$d" > /dev/null 2>&1`,
		// The secret is optional: a stack started before it
		// existed has no file, and must still read as healthy.
		"s=''; if [ -r " + SecretFile + " ]; then read -r s < " +
			SecretFile + " || s=''; fi",
		`printf '%s %s %s %s\n' "$d" "$v" "$w" "$s"`,
	}, "; ")
}

// stackPIDFiles names every pid file any backend records, newest
// process first so a server is killed before the framebuffer it draws
// on. It is one list rather than a per-backend one because teardown
// must work against a stack it did not start — a pod restarted under a
// different backend still has to converge on "nothing running".
var stackPIDFiles = []string{
	"novnc.pid", "x11vnc.pid", "xvnc.pid", "xvfb.pid",
}

// stopScript kills the stack and removes the marker. Every step
// tolerates absence: teardown must converge on "nothing running"
// whether or not anything was, and a pid file for the backend that
// did *not* start this stack is simply one more absence.
//
// Like healthScript this is shared by every backend: it kills PIDs
// recorded in the state dir, which is a fact about the state dir
// rather than about any server.
func stopScript(opts StackOptions) string {
	steps := make([]string, 0, len(stackPIDFiles)+2)
	for _, f := range stackPIDFiles {
		steps = append(steps, fmt.Sprintf(
			"[ -f %s/%s ] && kill \"$(cat %s/%s)\" 2>/dev/null || true",
			StateDir, f, StateDir, f))
	}
	steps = append(steps, fmt.Sprintf(
		"vncserver -kill :%d > /dev/null 2>&1 || true",
		opts.Display))

	rm := make([]string, 0, len(stackPIDFiles)+1)
	rm = append(rm, MarkerFile, SecretFile)
	for _, f := range stackPIDFiles {
		rm = append(rm, StateDir+"/"+f)
	}
	steps = append(steps, "rm -f "+strings.Join(rm, " "))

	return strings.Join(steps, "; ")
}

// parseHealth reads "display vnc_port web_port [secret]" off the
// probe output.
//
// The secret is optional, so the parse anchors on the three numeric
// fields rather than on position: a stack started before the secret
// existed prints three fields, and shell noise ahead of the marker
// (motd, warnings) must not shift either shape. The numbers are found
// as the last run of three parseable integers; anything after them is
// the secret.
func parseHealth(out string) (Stack, bool, error) {
	fields := strings.Fields(strings.TrimSpace(out))
	if len(fields) < 3 {
		return Stack{}, false, nil
	}

	// Walk back to the last position where three integers start.
	for i := len(fields) - 3; i >= 0; i-- {
		nums := make([]int, 3)
		ok := true
		for j := 0; j < 3; j++ {
			n, err := strconv.Atoi(fields[i+j])
			if err != nil {
				ok = false
				break
			}
			nums[j] = n
		}
		if !ok {
			continue
		}
		if nums[0] < 0 || nums[1] <= 0 || nums[2] <= 0 {
			continue
		}
		secret := ""
		if rest := fields[i+3:]; len(rest) == 1 {
			secret = rest[0]
		}
		return Stack{
			Display: nums[0],
			VNCPort: nums[1],
			WebPort: nums[2],
			Secret:  secret,
		}, true, nil
	}
	return Stack{}, false, nil
}
