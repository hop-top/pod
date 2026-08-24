package computeruse

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
)

// envelope unwraps err into the structured *output.Error a CLI seam
// renders, failing the test when it is an unstructured error.
func envelope(t *testing.T, err error) *output.Error {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	var e *output.Error
	if !errors.As(err, &e) {
		t.Fatalf("expected *output.Error, got %T: %v", err, err)
	}
	return e
}

func TestParseBackend(t *testing.T) {
	tests := []struct {
		in      string
		want    Backend
		wantErr bool
	}{
		// Empty is auto so a zero StackOptions keeps working.
		{in: "", want: BackendAuto},
		{in: "auto", want: BackendAuto},
		{in: "tigervnc", want: BackendTigerVNC},
		{in: "x11vnc", want: BackendX11VNC},
		// noVNC is the browser bridge, never a backend choice: it
		// fronts both, so naming it here is a category error.
		{in: "novnc", wantErr: true},
		{in: "kasmvnc", wantErr: true},
		{in: "TigerVNC", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseBackend(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseBackend(%q) = %q, want an error",
						tt.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseBackend(%q): %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("ParseBackend(%q) = %q, want %q",
					tt.in, got, tt.want)
			}
		})
	}
}

// TestStackOptionsDefaultsToAuto pins the default: pod must not assume
// which RFB server an image carries, so the zero value probes.
func TestStackOptionsDefaultsToAuto(t *testing.T) {
	if got := (StackOptions{}).resolve().Backend; got != BackendAuto {
		t.Errorf("default backend = %q, want %q", got, BackendAuto)
	}
	if got := (StackOptions{Backend: BackendX11VNC}).
		resolve().Backend; got != BackendX11VNC {
		t.Errorf("explicit backend = %q, want %q", got, BackendX11VNC)
	}
}

// TestDetectionPicksAnAvailableBackend is the point of binaries():
// what pod starts follows from what the pod has, not from a constant
// in the source.
func TestDetectionPicksAnAvailableBackend(t *testing.T) {
	tests := []struct {
		name string
		// present is what `command -v` finds on the pod.
		present []string
		// wantMarker is a substring unique to the chosen
		// backend's start script.
		wantMarker string
		// wantAbsent must not appear: the other backend's server.
		wantAbsent string
	}{
		{
			name:       "both available prefers tigervnc",
			present:    allBinaries(),
			wantMarker: "Xvnc :1",
			wantAbsent: "x11vnc -display",
		},
		{
			name: "only x11vnc available",
			present: []string{
				"Xvfb", "x11vnc", "novnc_proxy",
			},
			wantMarker: "x11vnc -display :1",
			wantAbsent: "Xvnc :1",
		},
		{
			name: "only tigervnc available",
			present: []string{
				"Xvnc", "vncpasswd", "novnc_proxy",
			},
			wantMarker: "Xvnc :1",
			wantAbsent: "x11vnc -display",
		},
		{
			// A half-present backend must not be chosen: Xvfb
			// with no x11vnc is a framebuffer nothing serves.
			name: "partial x11vnc falls through to tigervnc",
			present: []string{
				"Xvfb", "Xvnc", "vncpasswd", "novnc_proxy",
			},
			wantMarker: "Xvnc :1",
			wantAbsent: "x11vnc -display",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &fakeSSHClient{Responses: append(
				[]fakeResponse{{
					Match: "read -r d v w", Err: errProbe,
				}},
				hasBinaries(tt.present...)...,
			)}
			p := NewProvisioner(client)

			if _, err := p.Ensure(
				context.Background(), testPod(), connFake{f: client},
			); err != nil {
				t.Fatalf("Ensure: %v", err)
			}

			if n := client.countCommands(tt.wantMarker); n != 1 {
				t.Errorf("commands containing %q = %d, want 1",
					tt.wantMarker, n)
			}
			if n := client.countCommands(tt.wantAbsent); n != 0 {
				t.Errorf("commands containing %q = %d, want 0",
					tt.wantAbsent, n)
			}
		})
	}
}

// TestPreflightFailsWithAStructuredEnvelope is the courtesy the raw
// script never gave: a pod with no RFB server refuses by name, with
// the packages to install, instead of dying on "command not found".
func TestPreflightFailsWithAStructuredEnvelope(t *testing.T) {
	client := &fakeSSHClient{Responses: append(
		[]fakeResponse{{Match: "read -r d v w", Err: errProbe}},
		// A bare image: the bridge is there, no RFB server is.
		hasBinaries("novnc_proxy")...,
	)}
	p := NewProvisioner(client)

	_, err := p.Ensure(context.Background(), testPod(), connFake{f: client})
	env := envelope(t, err)

	if env.Code != output.CodeNotFound {
		t.Errorf("code = %q, want %q", env.Code, output.CodeNotFound)
	}
	if env.ExitCode != 3 {
		t.Errorf("exit code = %d, want 3", env.ExitCode)
	}
	if !strings.Contains(env.Message, "my-rig") {
		t.Errorf("message does not name the pod: %q", env.Message)
	}
	if env.SuggestedFix == "" {
		t.Error("envelope carries no suggested fix")
	}
	// Auto has to offer every candidate, since the user picks which
	// package set to install.
	joined := strings.Join(env.Alternatives, " ")
	for _, want := range []string{
		"tigervnc-standalone-server", "xvfb", "x11vnc",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("alternatives do not name %q: %v",
				want, env.Alternatives)
		}
	}

	// Nothing may have been started: preflight refuses before any
	// start command goes out.
	for _, bad := range []string{"Xvnc :", "x11vnc -display", "Xvfb :"} {
		if n := client.countCommands(bad); n != 0 {
			t.Errorf("preflight failure still issued %q %d times",
				bad, n)
		}
	}
}

// TestPreflightNamesTheMissingBinary covers the pinned-backend case,
// where pod knows exactly which executables were wanted and can say so
// rather than listing every candidate.
func TestPreflightNamesTheMissingBinary(t *testing.T) {
	tests := []struct {
		name        string
		backend     Backend
		present     []string
		wantBinary  string
		wantPackage string
	}{
		{
			name:        "tigervnc pinned, no Xvnc",
			backend:     BackendTigerVNC,
			present:     []string{"vncpasswd", "novnc_proxy"},
			wantBinary:  "Xvnc",
			wantPackage: "tigervnc-standalone-server",
		},
		{
			name:        "x11vnc pinned, no Xvfb",
			backend:     BackendX11VNC,
			present:     []string{"x11vnc", "novnc_proxy"},
			wantBinary:  "Xvfb",
			wantPackage: "xvfb",
		},
		{
			name:        "x11vnc pinned, no bridge",
			backend:     BackendX11VNC,
			present:     []string{"Xvfb", "x11vnc"},
			wantBinary:  "novnc_proxy",
			wantPackage: "novnc",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &fakeSSHClient{Responses: append(
				[]fakeResponse{{
					Match: "read -r d v w", Err: errProbe,
				}},
				hasBinaries(tt.present...)...,
			)}
			p := &Provisioner{
				Options: StackOptions{Backend: tt.backend},
			}

			_, err := p.Ensure(context.Background(), testPod(), connFake{f: client})
			env := envelope(t, err)

			if env.Code != output.CodeNotFound {
				t.Errorf("code = %q, want %q",
					env.Code, output.CodeNotFound)
			}
			if !strings.Contains(env.Message, tt.wantBinary) {
				t.Errorf("message does not name the missing %q: %q",
					tt.wantBinary, env.Message)
			}
			if !strings.Contains(env.Message, tt.backend.String()) {
				t.Errorf("message does not name the backend %q: %q",
					tt.backend, env.Message)
			}
			if !strings.Contains(env.SuggestedFix, tt.wantPackage) {
				t.Errorf("fix does not name the package %q: %q",
					tt.wantPackage, env.SuggestedFix)
			}
		})
	}
}

// TestPinnedBackendIsNotSubstituted: asking for one backend on a pod
// that only has the other must fail, never silently start the other.
// A view the user did not ask for is worse than a refusal.
func TestPinnedBackendIsNotSubstituted(t *testing.T) {
	client := &fakeSSHClient{Responses: append(
		[]fakeResponse{{Match: "read -r d v w", Err: errProbe}},
		hasBinaries("Xvfb", "x11vnc", "novnc_proxy")...,
	)}
	p := &Provisioner{
		Options: StackOptions{Backend: BackendTigerVNC},
	}

	if _, err := p.Ensure(
		context.Background(), testPod(), connFake{f: client},
	); err == nil {
		t.Fatal("Ensure substituted a backend the user did not pin")
	}
	if n := client.countCommands("x11vnc -display"); n != 0 {
		t.Errorf("started x11vnc despite tigervnc being pinned (%d)", n)
	}
}

// TestEnsureTwiceStartsOneServerPerBackend is TestEnsureTwiceStartsOne
// Xvnc's equivalent for each backend: idempotence is a property of
// Ensure, so swapping the RFB server must not cost it.
func TestEnsureTwiceStartsOneServerPerBackend(t *testing.T) {
	tests := []struct {
		backend Backend
		present []string
		marker  string
	}{
		{
			backend: BackendTigerVNC,
			present: []string{"Xvnc", "vncpasswd", "novnc_proxy"},
			marker:  "Xvnc :",
		},
		{
			backend: BackendX11VNC,
			present: []string{"Xvfb", "x11vnc", "novnc_proxy"},
			marker:  "x11vnc -display",
		},
	}

	for _, tt := range tests {
		t.Run(tt.backend.String(), func(t *testing.T) {
			client := &fakeSSHClient{Responses: append(
				[]fakeResponse{{
					Match: "read -r d v w", Err: errProbe,
				}},
				hasBinaries(tt.present...)...,
			)}
			p := &Provisioner{
				Options: StackOptions{Backend: tt.backend},
			}
			ctx := context.Background()

			first, err := p.Ensure(ctx, testPod(), connFake{f: client})
			if err != nil {
				t.Fatalf("first Ensure: %v", err)
			}

			// The stack the first call started now answers.
			client.Responses = []fakeResponse{{
				Match: "read -r d v w",
				Out:   "1 5901 6080\n",
			}}

			second, err := p.Ensure(ctx, testPod(), connFake{f: client})
			if err != nil {
				t.Fatalf("second Ensure: %v", err)
			}
			if !second.Reused {
				t.Error("second Ensure did not report reuse")
			}
			if second != (Stack{
				Display: first.Display,
				VNCPort: first.VNCPort,
				WebPort: first.WebPort,
				Reused:  true,
			}) {
				t.Errorf("second stack %+v differs from first %+v",
					second, first)
			}
			if n := client.countCommands(tt.marker); n != 1 {
				t.Errorf("%s start commands across two Ensures = %d,"+
					" want 1", tt.marker, n)
			}
			// The reuse path must not even probe: a live stack
			// settles the question of which backend is running.
			if n := client.countCommands(probeMarker); n != 1 {
				t.Errorf("binary probes = %d, want 1", n)
			}
		})
	}
}

// TestProbeScriptTolerantOfAbsence: the probe reports what is there
// and stays quiet about what is not, so a missing binary is a datum
// rather than a failed command.
func TestProbeScriptTolerantOfAbsence(t *testing.T) {
	script := probeScript([]string{"Xvnc", "novnc_proxy"})
	for _, want := range []string{
		"command -v Xvnc", "command -v novnc_proxy", "|| true",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("probe script missing %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "set -e") {
		t.Errorf("probe script aborts on the first absent binary:\n%s",
			script)
	}
}

func TestParseProbe(t *testing.T) {
	names := []string{"Xvnc", "vncpasswd", "novnc_proxy"}
	tests := []struct {
		name string
		out  string
		want map[string]bool
	}{
		{
			name: "all present",
			out:  "Xvnc\nvncpasswd\nnovnc_proxy\n",
			want: map[string]bool{
				"Xvnc": true, "vncpasswd": true, "novnc_proxy": true,
			},
		},
		{
			name: "none present",
			out:  "",
			want: map[string]bool{
				"Xvnc": false, "vncpasswd": false, "novnc_proxy": false,
			},
		},
		{
			// Shell noise ahead of the answers must not promote
			// anything: only names we asked about count.
			name: "motd noise",
			out:  "Welcome to the pod\nLast login: Tue\nXvnc\n",
			want: map[string]bool{
				"Xvnc": true, "vncpasswd": false, "novnc_proxy": false,
			},
		},
		{
			// A name we never asked about must not appear in the
			// result at all.
			name: "unrelated output",
			out:  "x11vnc\nXvnc\n",
			want: map[string]bool{
				"Xvnc": true, "vncpasswd": false, "novnc_proxy": false,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseProbe(tt.out, names)
			if len(got) != len(tt.want) {
				t.Fatalf("parseProbe = %v, want %v", got, tt.want)
			}
			for k, w := range tt.want {
				if got[k] != w {
					t.Errorf("parseProbe[%q] = %v, want %v",
						k, got[k], w)
				}
			}
		})
	}
}

func TestMissingBinaries(t *testing.T) {
	have := map[string]bool{"Xvnc": true, "vncpasswd": false}
	got := missingBinaries(have, []string{"Xvnc", "vncpasswd", "novnc_proxy"})
	want := []string{"novnc_proxy", "vncpasswd"}
	if len(got) != len(want) {
		t.Fatalf("missingBinaries = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("missingBinaries[%d] = %q, want %q",
				i, got[i], want[i])
		}
	}
}

// TestDebianPackagesMatchTrixie pins the binary -> package map against
// what Debian actually ships.
//
// The map is data, so it is tested as data. This test cannot run apt,
// so the empirical check was done once, by hand, in a
// debian:trixie-slim container against tigervnc 1.15.0+dfsg-2.1~deb13u1,
// xvfb 2:21.1.16-1.3+deb13u3, x11vnc 0.9.17-1 and novnc 1:1.6.0-2. Each
// row records the file dpkg attributes to the package, which is the
// evidence for that row.
//
// To re-verify any row:
//
//	docker run --rm debian:trixie-slim sh -c '
//	  apt-get update -qq && apt-get install -y -qq <package> &&
//	  dpkg -S "$(readlink -f "$(command -v <binary>)")"'
//
// For novnc_proxy there is nothing on PATH to resolve, so instead:
//
//	dpkg -L novnc | grep novnc_proxy
//
// Two rows here were wrong before this table existed, both from
// reasoning about package names rather than asking dpkg: vncpasswd was
// attributed to tigervnc-common (which ships only
// /usr/bin/tigervncconfig and provides neither TigerVNC executable pod
// calls), and novnc_proxy was assumed to land on PATH.
func TestDebianPackagesMatchTrixie(t *testing.T) {
	verified := []struct {
		binary string
		pkg    string
		// evidence is the path dpkg attributes to pkg.
		evidence string
	}{
		{
			binary:   "Xvnc",
			pkg:      "tigervnc-standalone-server",
			evidence: "/usr/bin/Xtigervnc",
		},
		{
			binary:   "vncpasswd",
			pkg:      "tigervnc-tools",
			evidence: "/usr/bin/tigervncpasswd",
		},
		{
			binary:   "Xvfb",
			pkg:      "xvfb",
			evidence: "/usr/bin/Xvfb",
		},
		{
			binary:   "x11vnc",
			pkg:      "x11vnc",
			evidence: "/usr/bin/x11vnc",
		},
		{
			binary:   "novnc_proxy",
			pkg:      "novnc",
			evidence: "/usr/share/novnc/utils/novnc_proxy",
		},
	}

	for _, v := range verified {
		t.Run(v.binary, func(t *testing.T) {
			got, ok := debianPackages[v.binary]
			if !ok {
				t.Fatalf("no package for %q; %s is provided by %s",
					v.binary, v.evidence, v.pkg)
			}
			if got != v.pkg {
				t.Errorf("debianPackages[%q] = %q, want %q (%s)",
					v.binary, got, v.pkg, v.evidence)
			}
		})
	}

	// Every executable a backend needs must be covered, or a real pod
	// gets "install novnc_proxy" instead of "install novnc".
	for _, b := range backends() {
		for _, n := range requiredBinaries(b) {
			if _, ok := debianPackages[n]; !ok {
				t.Errorf("%s needs %q but no package maps to it",
					b.name(), n)
			}
		}
	}

	// tigervnc-common is a support package. Naming it would send the
	// user to install something that fixes nothing.
	for bin, pkg := range debianPackages {
		if pkg == "tigervnc-common" {
			t.Errorf("debianPackages[%q] = %q, which ships neither "+
				"Xvnc nor vncpasswd", bin, pkg)
		}
	}
}

// TestProbeAcceptsNovncOffPath: Debian's novnc package installs no
// /usr/bin entry and registers no alternative, so `command -v
// novnc_proxy` fails on a correctly installed pod. A PATH-only probe
// would reject that pod and hand back a hint it already satisfies.
func TestProbeAcceptsNovncOffPath(t *testing.T) {
	script := probeScript([]string{"Xvnc", novncBinary})

	// The off-PATH allowance is scoped to the bridge: everything else
	// is still PATH-only, so a pod without a real Xvnc cannot sneak
	// past by having a file somewhere.
	if strings.Contains(lookupExpr("Xvnc"), "test -x") {
		t.Errorf("Xvnc gained an off-PATH fallback: %s",
			lookupExpr("Xvnc"))
	}
	for _, p := range novncFallbackPaths {
		if !strings.Contains(script, "test -x "+p) {
			t.Errorf("probe does not look in %s:\n%s", p, script)
		}
	}

	// Each lookup must be braced, so the redirection silences every
	// alternative in it. Unbraced, `command -v` prints the path it
	// found and that word joins the probe's own answers — verified in
	// a trixie container, where the line emitted
	// "/usr/local/bin/novnc_proxy" alongside "novnc_proxy".
	for _, n := range []string{"Xvnc", novncBinary} {
		want := fmt.Sprintf("{ %s ; } > /dev/null 2>&1 && echo %s",
			lookupExpr(n), n)
		if !strings.Contains(script, want) {
			t.Errorf("lookup for %q is unguarded, so it can print a "+
				"path into the probe output:\n%s", n, script)
		}
	}

	// A pod carrying only the off-PATH script must pass preflight and
	// actually be started, not merely fail differently.
	client := &fakeSSHClient{Responses: append(
		[]fakeResponse{{Match: "read -r d v w", Err: errProbe}},
		hasBinaries("Xvnc", "vncpasswd", novncBinary)...,
	)}
	p := NewProvisioner(client)
	if _, err := p.Ensure(
		context.Background(), testPod(), connFake{f: client},
	); err != nil {
		t.Fatalf("Ensure: %v", err)
	}

	// The start script has to resolve the bridge the same way the
	// probe accepted it, or preflight passes and the start dies on
	// "novnc_proxy: command not found".
	var start string
	for _, c := range client.Commands {
		if strings.Contains(c, "novnc.pid") {
			start = c
		}
	}
	if start == "" {
		t.Fatal("no start script launched the bridge")
	}
	for _, p := range novncFallbackPaths {
		if !strings.Contains(start, p) {
			t.Errorf("start script cannot reach %s:\n%s", p, start)
		}
	}
	if !strings.Contains(start, "command -v "+novncBinary) {
		t.Errorf("start script skips PATH for the bridge:\n%s", start)
	}
}

// TestNovncMissingStillRefuses: looking beyond PATH must widen where
// the bridge may live, not stop the preflight from ever failing.
func TestNovncMissingStillRefuses(t *testing.T) {
	client := &fakeSSHClient{Responses: append(
		[]fakeResponse{{Match: "read -r d v w", Err: errProbe}},
		// RFB server present, bridge absent everywhere.
		hasBinaries("Xvnc", "vncpasswd")...,
	)}
	p := NewProvisioner(client)

	_, err := p.Ensure(context.Background(), testPod(), connFake{f: client})
	if err == nil {
		t.Fatal("Ensure succeeded with no noVNC bridge")
	}
	env := envelope(t, err)
	if !strings.Contains(
		strings.Join(env.Alternatives, " ")+env.SuggestedFix, "novnc",
	) {
		t.Errorf("refusal does not name the novnc package: %+v", env)
	}
}

func TestPackagesFor(t *testing.T) {
	tests := []struct {
		name    string
		missing []string
		want    []string
	}{
		{
			// Both TigerVNC executables are generic names Debian
			// registers through update-alternatives, and they resolve
			// into two *different* packages. See
			// TestDebianPackagesMatchTrixie for the provenance.
			name:    "tigervnc executables",
			missing: []string{"Xvnc", "vncpasswd"},
			want: []string{
				"tigervnc-standalone-server", "tigervnc-tools",
			},
		},
		{
			name:    "x11vnc executables",
			missing: []string{"Xvfb", "x11vnc"},
			want:    []string{"x11vnc", "xvfb"},
		},
		{
			name:    "the bridge",
			missing: []string{"novnc_proxy"},
			want:    []string{"novnc"},
		},
		{
			// An unmapped executable degrades to naming itself
			// rather than going silent.
			name:    "unknown executable",
			missing: []string{"weston"},
			want:    []string{"weston"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := packagesFor(tt.missing)
			if len(got) != len(tt.want) {
				t.Fatalf("packagesFor(%v) = %v, want %v",
					tt.missing, got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Errorf("packagesFor[%d] = %q, want %q",
						i, got[i], tt.want[i])
				}
			}
		})
	}
}

// TestSharedScriptsAreBackendAgnostic pins the seam: only the start
// script may name a server. If a backend name leaks into the health
// probe or the stop script, Ensure/Health/Teardown would have to start
// branching on the backend and the seam is in the wrong place.
func TestSharedScriptsAreBackendAgnostic(t *testing.T) {
	health := healthScript()
	if !strings.Contains(health, `xdpyinfo -display ":$d"`) {
		t.Errorf("health probe no longer asks the display:\n%s", health)
	}
	for _, server := range []string{"Xvnc", "x11vnc", "Xvfb"} {
		if strings.Contains(health, server) {
			t.Errorf("health probe names the %s server, so it is no "+
				"longer backend-agnostic:\n%s", server, health)
		}
	}

	stop := stopScript(StackOptions{}.resolve())
	// The stop script reaps pid FILES, which is a fact about the
	// state dir; it must never invoke a server binary to do it.
	for _, invocation := range []string{
		"Xvnc :", "x11vnc -display", "Xvfb :",
	} {
		if strings.Contains(stop, invocation) {
			t.Errorf("stop script invokes %q rather than reaping "+
				"pids:\n%s", invocation, stop)
		}
	}
	for _, f := range stackPIDFiles {
		if !strings.Contains(stop, f) {
			t.Errorf("stop script leaves %s behind:\n%s", f, stop)
		}
	}
}

// TestBackendRegistryIsClosed guards the detection order and the set
// itself: TigerVNC first because one process is one thing to
// supervise, and nothing beyond these two.
func TestBackendRegistryIsClosed(t *testing.T) {
	got := backends()
	want := []Backend{BackendTigerVNC, BackendX11VNC}
	if len(got) != len(want) {
		t.Fatalf("backends() has %d entries, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].name() != w {
			t.Errorf("backends()[%d] = %q, want %q",
				i, got[i].name(), w)
		}
	}
	if _, err := backendFor(BackendAuto); err == nil {
		t.Error("backendFor(auto) resolved; auto is only for probing")
	}
}

// TestStartScriptSecurity pins the three properties the display stack
// is not allowed to lose, for every backend: it is unreachable off the
// pod, viewers cannot send input, and the credential is not baked into
// the source. Swapping the RFB server is allowed to change the flag
// spellings; it is not allowed to change the properties.
func TestStartScriptSecurity(t *testing.T) {
	tests := []struct {
		name Backend
		// loopback is the backend-native flag binding the RFB
		// socket to loopback.
		loopback string
		// viewOnly is the backend-native server-side input block.
		viewOnly []string
		// forbidden are spellings that look like they enforce
		// view-only but do not.
		forbidden []string
	}{
		{
			// TigerVNC has no -ViewOnly parameter; dropping key
			// and pointer events is the only server-side
			// enforcement it offers.
			name:     BackendTigerVNC,
			loopback: "-localhost yes",
			viewOnly: []string{
				"-AcceptKeyEvents=0", "-AcceptPointerEvents=0",
			},
			forbidden: []string{"-ViewOnly"},
		},
		{
			// x11vnc(1): "-viewonly — All VNC clients can only
			// watch". -localhost implies "-listen localhost".
			name:      BackendX11VNC,
			loopback:  "-localhost",
			viewOnly:  []string{"-viewonly"},
			forbidden: []string{"-ViewOnly", "-AcceptKeyEvents"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name.String(), func(t *testing.T) {
			b, err := backendFor(tt.name)
			if err != nil {
				t.Fatalf("backendFor: %v", err)
			}
			script := b.start(
				StackOptions{}.resolve(),
				Stack{Display: 1, VNCPort: 5901, WebPort: 6080},
			)

			t.Run("bound to loopback", func(t *testing.T) {
				if !strings.Contains(script, tt.loopback) {
					t.Errorf("RFB server is not localhost-only "+
						"(want %q):\n%s", tt.loopback, script)
				}
				if !strings.Contains(script, "--listen localhost:") {
					t.Errorf("noVNC is not localhost-only:\n%s",
						script)
				}
				// No socket may be offered on a wildcard
				// address — ADR-005/ADR-014 admit no public
				// ports at all.
				for _, bad := range []string{
					"--listen 0.0.0.0", "-listen 0.0.0.0",
					"--listen :", "-rfbportv6",
				} {
					if strings.Contains(script, bad) {
						t.Errorf("start script binds publicly "+
							"via %q:\n%s", bad, script)
					}
				}
			})

			t.Run("view-only enforced at the server",
				func(t *testing.T) {
					for _, want := range tt.viewOnly {
						if !strings.Contains(script, want) {
							t.Errorf("start script missing %q:"+
								"\n%s", want, script)
						}
					}
					for _, bad := range tt.forbidden {
						if strings.Contains(script, bad) {
							t.Errorf("start script uses %q, "+
								"which this backend does not "+
								"accept:\n%s", bad, script)
						}
					}
				})

			t.Run("no hardcoded password", func(t *testing.T) {
				if !strings.Contains(script, "/dev/urandom") {
					t.Errorf("password is not generated from a "+
						"random source:\n%s", script)
				}
				if !strings.Contains(script, "chmod 600 ") {
					t.Errorf("password file is not mode 600:\n%s",
						script)
				}
				// A literal password anywhere in the script
				// would be the same defect under any spelling.
				for _, bad := range []string{
					"printf '%s' view", "-passwd ",
				} {
					if strings.Contains(script, bad) {
						t.Errorf("start script carries a literal "+
							"password via %q:\n%s", bad, script)
					}
				}
			})
		})
	}
}

// TestTigerVNCPasswordHandling pins the TigerVNC-specific half: the
// random text goes through vncpasswd, which is the only thing that
// writes the obscured rfbauth format Xvnc reads.
func TestTigerVNCPasswordHandling(t *testing.T) {
	script := tigerVNCBackend{}.start(
		StackOptions{}.resolve(),
		Stack{Display: 1, VNCPort: 5901, WebPort: 6080},
	)
	// The requirement is that the random TEXT reaches vncpasswd on
	// stdin, not which redirection carries it: the plaintext is now
	// written to SecretFile first, so the owner can be handed a
	// working view URL, and vncpasswd reads that same text back.
	if !strings.Contains(script, "vncpasswd -f < "+SecretFile) {
		t.Errorf("password text is not fed to vncpasswd:\n%s",
			script)
	}
	if strings.Contains(script, "vncpasswd -f < /dev/urandom") {
		t.Errorf("binary is fed to vncpasswd as a password:\n%s",
			script)
	}
	// The secret vncpasswd reads must be the one the viewer is
	// handed; a second draw would obscure a different password.
	if strings.Count(script, "/dev/urandom") != 1 {
		t.Errorf("password drawn more than once:\n%s", script)
	}
}

// TestX11VNCPasswordHandling pins the x11vnc-specific half.
//
// -passwdfile reads the password as plain text from the first line of
// a file. -storepasswd is the wrong tool here: x11vnc(1) spells it
// "-storepasswd pass file", taking the password as an argv word, which
// would put the credential in ps output on the pod.
func TestX11VNCPasswordHandling(t *testing.T) {
	script := x11VNCBackend{}.start(
		StackOptions{}.resolve(),
		Stack{Display: 1, VNCPort: 5901, WebPort: 6080},
	)
	if !strings.Contains(script, "-passwdfile "+StateDir+"/passwd") {
		t.Errorf("x11vnc does not read the password from a file:\n%s",
			script)
	}
	if strings.Contains(script, "-storepasswd") {
		t.Errorf("password passed on the command line via "+
			"-storepasswd, visible in ps:\n%s", script)
	}
	// A lone -passwdfile line is a FULL-ACCESS password, exactly as
	// with an rfbauth file. It is a connection gate, never the
	// view-only mechanism — that is -viewonly's job.
	if !strings.Contains(script, "-viewonly") {
		t.Errorf("x11vnc relies on the password file for view-only:"+
			"\n%s", script)
	}
}

// TestX11VNCPairsXvfbWithTheSameDisplay is the two-process property:
// x11vnc has no framebuffer of its own, so it must attach to the
// display Xvfb created, and must not race it.
func TestX11VNCPairsXvfbWithTheSameDisplay(t *testing.T) {
	script := x11VNCBackend{}.start(
		StackOptions{Display: 7, Geometry: "1920x1080", Depth: 16}.
			resolve(),
		Stack{Display: 7, VNCPort: 5907, WebPort: 6080},
	)
	for _, want := range []string{
		// Xvfb spells geometry and depth as one -screen argument.
		"Xvfb :7 -screen 0 1920x1080x16",
		"x11vnc -display :7",
		"-rfbport 5907",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("start script missing %q:\n%s", want, script)
		}
	}
	if !strings.Contains(script, `xdpyinfo -display ":7"`) {
		t.Errorf("x11vnc does not wait for Xvfb to answer:\n%s",
			script)
	}
	if strings.Index(script, "Xvfb :7") >
		strings.Index(script, "x11vnc -display") {
		t.Errorf("x11vnc starts before the framebuffer:\n%s", script)
	}
}

// TestBackendBinaries pins what each backend declares it needs. This
// is the list the preflight probes, so an omission here is a raw
// "command not found" on a real pod.
func TestBackendBinaries(t *testing.T) {
	tests := []struct {
		backend Backend
		want    []string
	}{
		{BackendTigerVNC, []string{"Xvnc", "vncpasswd"}},
		{BackendX11VNC, []string{"Xvfb", "x11vnc"}},
	}

	for _, tt := range tests {
		t.Run(tt.backend.String(), func(t *testing.T) {
			b, err := backendFor(tt.backend)
			if err != nil {
				t.Fatalf("backendFor: %v", err)
			}

			got := b.binaries()
			if len(got) != len(tt.want) {
				t.Fatalf("binaries() = %v, want %v", got, tt.want)
			}
			for i, w := range tt.want {
				if got[i] != w {
					t.Errorf("binaries()[%d] = %q, want %q",
						i, got[i], w)
				}
			}

			// Every declared binary must actually appear in the
			// script, or the probe is checking for the wrong
			// thing.
			script := b.start(
				StackOptions{}.resolve(),
				Stack{Display: 1, VNCPort: 5901, WebPort: 6080},
			)
			for _, n := range requiredBinaries(b) {
				if !strings.Contains(script, n) {
					t.Errorf("binaries() lists %q but the start "+
						"script never calls it:\n%s", n, script)
				}
			}

			// noVNC is the browser bridge for every backend, not
			// an alternative to any of them.
			if !strings.Contains(
				strings.Join(requiredBinaries(b), " "), "novnc_proxy",
			) {
				t.Errorf("required binaries omit the noVNC bridge: %v",
					requiredBinaries(b))
			}
		})
	}
}
