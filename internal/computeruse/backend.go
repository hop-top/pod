package computeruse

import (
	"fmt"
	"sort"
	"strings"

	"hop.top/kit/go/console/output"
)

// Backend names the RFB server that owns the framebuffer.
//
// The swappable axis is the RFB server only. noVNC is not an
// alternative to either of these: it is the websocket bridge that lets
// a browser speak RFB at all, so it fronts *both* backends and is not
// part of this choice (ADR-014).
type Backend string

const (
	// BackendTigerVNC is TigerVNC's Xvnc: framebuffer and RFB server
	// in one process. Debian ships it as tigervnc-standalone-server.
	BackendTigerVNC Backend = "tigervnc"
	// BackendX11VNC is Xvfb plus x11vnc: two processes, where x11vnc
	// attaches to the display Xvfb created. Debian ships these as
	// xvfb and x11vnc.
	BackendX11VNC Backend = "x11vnc"
	// BackendAuto asks the provisioner to probe the pod and pick
	// whichever backend it actually has. It is the default, because
	// which RFB server an image carries is a property of the image,
	// not of pod.
	BackendAuto Backend = "auto"
)

func (b Backend) String() string { return string(b) }

// ParseBackend converts a string into a Backend, rejecting anything
// outside the closed set. The empty string means BackendAuto so a
// zero StackOptions keeps working.
func ParseBackend(s string) (Backend, error) {
	switch Backend(s) {
	case "", BackendAuto:
		return BackendAuto, nil
	case BackendTigerVNC:
		return BackendTigerVNC, nil
	case BackendX11VNC:
		return BackendX11VNC, nil
	default:
		return "", fmt.Errorf(
			"unknown computer-use backend: %q "+
				"(want auto, tigervnc, or x11vnc)", s)
	}
}

// displayBackend is one way of getting an RFB server onto a pod.
//
// Only the start script differs between implementations. The health
// probe asks xdpyinfo whether the display is answering and the stop
// script kills recorded PIDs, so both work whichever backend created
// the display — which is why Ensure, Health, and Teardown never
// branch on the backend.
type displayBackend interface {
	// name is the Backend this implements.
	name() Backend
	// binaries lists the remote executables the start script calls.
	// The provisioner probes for these before running anything, so
	// a pod missing a package fails with a structured error naming
	// it rather than a raw shell error.
	binaries() []string
	// start renders the remote script that brings the stack up.
	start(opts StackOptions, stack Stack) string
}

// backends is the registry, in detection preference order. TigerVNC
// leads because one process is one thing to supervise and one PID to
// reap; x11vnc is the fallback for images that carry Xvfb instead.
func backends() []displayBackend {
	return []displayBackend{tigerVNCBackend{}, x11VNCBackend{}}
}

// backendFor returns the implementation for b, or an error for
// BackendAuto, which only the probing path can resolve.
func backendFor(b Backend) (displayBackend, error) {
	for _, impl := range backends() {
		if impl.name() == b {
			return impl, nil
		}
	}
	return nil, fmt.Errorf("computer-use: no backend %q", b)
}

// novncBinary is the websocket bridge every backend needs. It is not
// backend-specific, so it is appended to whatever a backend requires
// rather than being listed by each of them.
const novncBinary = "novnc_proxy"

// requiredBinaries is everything the pod must carry for b to start:
// the backend's own executables plus the shared noVNC bridge.
func requiredBinaries(b displayBackend) []string {
	return append(b.binaries(), novncBinary)
}

// probeScript asks the pod which of the named executables it has,
// printing one name per line for those present. Absence is silent
// rather than fatal: the caller decides what a missing binary means,
// and for detection a missing binary is just "try the next backend".
func probeScript(names []string) string {
	parts := make([]string, 0, len(names))
	for _, n := range names {
		parts = append(parts, fmt.Sprintf(
			"command -v %s > /dev/null 2>&1 && echo %s || true", n, n))
	}
	return strings.Join(parts, "; ")
}

// parseProbe reads probeScript output into a set. Shell noise ahead of
// the answers (motd, warnings) cannot promote a binary to "present"
// because only exact matches for names we asked about are kept.
func parseProbe(out string, names []string) map[string]bool {
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = false
	}
	for _, f := range strings.Fields(out) {
		if _, ok := want[f]; ok {
			want[f] = true
		}
	}
	return want
}

// missingBinaries returns, sorted, the entries of need the pod lacks.
func missingBinaries(have map[string]bool, need []string) []string {
	var missing []string
	for _, n := range need {
		if !have[n] {
			missing = append(missing, n)
		}
	}
	sort.Strings(missing)
	return missing
}

// debianPackages maps remote executables onto the Debian/Ubuntu
// packages that provide them, so the preflight error tells the user
// what to install rather than only what is absent — the same courtesy
// `pod adapter install` gives.
var debianPackages = map[string]string{
	"Xvnc":        "tigervnc-standalone-server",
	"vncpasswd":   "tigervnc-common",
	"Xvfb":        "xvfb",
	"x11vnc":      "x11vnc",
	"novnc_proxy": "novnc",
}

// packagesFor names the packages providing missing, de-duplicated and
// sorted. An executable with no known package contributes itself, so
// the hint degrades to "install this" rather than going silent.
func packagesFor(missing []string) []string {
	seen := make(map[string]bool, len(missing))
	var pkgs []string
	for _, m := range missing {
		pkg, ok := debianPackages[m]
		if !ok {
			pkg = m
		}
		if !seen[pkg] {
			seen[pkg] = true
			pkgs = append(pkgs, pkg)
		}
	}
	sort.Strings(pkgs)
	return pkgs
}

// errMissingBinaries is the structured refusal for a pod that cannot
// run the backend it was asked for. NOT_FOUND (exit 3) is the same
// code an unknown adapter gets: the thing named does not exist here.
func errMissingBinaries(
	podName string, b Backend, missing []string,
) *output.Error {
	pkgs := packagesFor(missing)
	return &output.Error{
		Code: output.CodeNotFound,
		Message: fmt.Sprintf(
			"pod %q cannot run the %s display backend: %s not found",
			podName, b, strings.Join(missing, ", ")),
		SuggestedFix: fmt.Sprintf(
			"install %s on the pod, or pick a backend it has with "+
				"`computer-use.backend`",
			strings.Join(pkgs, " ")),
		ExitCode: 3,
	}
}

// errNoBackend is the refusal for BackendAuto finding nothing usable.
// It names every candidate's requirements rather than only the last
// one tried, so the user can choose which package set to install.
func errNoBackend(podName string, tried []displayBackend) *output.Error {
	alts := make([]string, 0, len(tried))
	for _, b := range tried {
		alts = append(alts, fmt.Sprintf(
			"%s: install %s",
			b.name(),
			strings.Join(packagesFor(requiredBinaries(b)), " ")))
	}
	return &output.Error{
		Code: output.CodeNotFound,
		Message: fmt.Sprintf(
			"pod %q has no usable display backend", podName),
		SuggestedFix: "install one of the listed package sets on the pod",
		Alternatives: alts,
		ExitCode:     3,
	}
}

// tigerVNCBackend runs TigerVNC's Xvnc, which carries the framebuffer
// and the RFB server in a single process.
type tigerVNCBackend struct{}

func (tigerVNCBackend) name() Backend { return BackendTigerVNC }

// binaries: Xvnc serves, vncpasswd writes the connection password.
func (tigerVNCBackend) binaries() []string {
	return []string{"Xvnc", "vncpasswd"}
}

// start renders the Xvnc + noVNC script.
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
// -localhost yes on Xvnc and --listen localhost: on the noVNC proxy is
// the no-public-ports rule made mechanical: neither socket is
// reachable off the pod, so the SSH forward is the only route in.
func (tigerVNCBackend) start(opts StackOptions, stack Stack) string {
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
		novncStep(stack),
		markerStep(opts, stack),
		fmt.Sprintf("export DISPLAY=:%d", opts.Display),
	}, "; ")
}

// x11VNCBackend runs Xvfb for the framebuffer and x11vnc for RFB, the
// two-process pairing. Every flag below is from the x11vnc(1) manual
// (LibVNC/x11vnc, 0.9.17).
type x11VNCBackend struct{}

func (x11VNCBackend) name() Backend { return BackendX11VNC }

// binaries: Xvfb owns the framebuffer, x11vnc serves it. There is no
// vncpasswd here — x11vnc reads a plaintext password with -passwdfile.
func (x11VNCBackend) binaries() []string {
	return []string{"Xvfb", "x11vnc"}
}

// start renders the Xvfb + x11vnc + noVNC script.
//
// The same three properties hold as for TigerVNC, through x11vnc's own
// spellings:
//
//   - -viewonly is x11vnc's native server-side input block: "All VNC
//     clients can only watch". It is the equivalent of TigerVNC's
//     -AcceptKeyEvents=0 -AcceptPointerEvents=0, not of any password
//     arrangement — with -passwdfile a lone password line is a
//     full-access password, exactly as with an rfbauth file, and a
//     view-only password is only ever a later line. So here too the
//     password is a connection gate and -viewonly does the blocking.
//   - -localhost implies "-listen localhost", so the RFB socket is
//     loopback-only; noVNC binds loopback separately.
//   - the password is generated fresh per start. It goes in via
//     -passwdfile rather than -storepasswd because -storepasswd takes
//     the password as an argv word ("-storepasswd pass file"), which
//     would expose it to anyone reading ps on the pod.
func (x11VNCBackend) start(opts StackOptions, stack Stack) string {
	return strings.Join([]string{
		"set -e",
		"mkdir -p " + StateDir,
		// Same random source and the same mode-600 file as the
		// TigerVNC path; x11vnc wants the password as text rather
		// than in vncpasswd's obscured format, so nothing encodes
		// it on the way in.
		fmt.Sprintf(
			"head -c 18 /dev/urandom | base64 | cut -c1-8 "+
				"> %s/passwd",
			StateDir),
		"chmod 600 " + StateDir + "/passwd",
		fmt.Sprintf(
			"Xvfb :%d -screen 0 %sx%d > %s/xvfb.log 2>&1 &",
			opts.Display, opts.Geometry, opts.Depth, StateDir),
		fmt.Sprintf("echo $! > %s/xvfb.pid", StateDir),
		// x11vnc attaches to the display Xvfb just created, so it
		// has to wait for that display to answer first.
		fmt.Sprintf(
			`for i in 1 2 3 4 5 6 7 8 9 10; do `+
				`xdpyinfo -display ":%d" > /dev/null 2>&1 && break; `+
				`sleep 1; done`,
			opts.Display),
		fmt.Sprintf(
			"x11vnc -display :%d -rfbport %d -localhost "+
				"-passwdfile %s/passwd -viewonly -forever "+
				"-shared > %s/x11vnc.log 2>&1 &",
			opts.Display, stack.VNCPort, StateDir, StateDir),
		fmt.Sprintf("echo $! > %s/x11vnc.pid", StateDir),
		novncStep(stack),
		markerStep(opts, stack),
		fmt.Sprintf("export DISPLAY=:%d", opts.Display),
	}, "; ")
}

// novncStep fronts the RFB port for the browser, also bound to
// loopback. It is identical for every backend because noVNC only ever
// speaks to a port, never to the server behind it.
func novncStep(stack Stack) string {
	return fmt.Sprintf(
		"novnc_proxy --vnc localhost:%d --listen localhost:%d "+
			"> %s/novnc.log 2>&1 & "+
			"echo $! > %s/novnc.pid",
		stack.VNCPort, stack.WebPort, StateDir, StateDir)
}

// markerStep writes the "display vncport webport" line the health
// probe reads back. Both backends populate it identically, which is
// what lets Health stay backend-agnostic.
func markerStep(opts StackOptions, stack Stack) string {
	return fmt.Sprintf(
		"printf '%%s %%s %%s\\n' %d %d %d > %s",
		opts.Display, stack.VNCPort, stack.WebPort, MarkerFile)
}
