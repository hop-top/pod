//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// This file drives the real `pod` binary as a subprocess.
//
// Everything else in the suite runs the command tree in-process, which
// is enough to inspect an error envelope but says nothing about the
// exit status the shell actually sees: the envelope-to-exit-code
// translation lives in cmd/pod, past the last seam an in-process test
// can reach. `go run` would not help either — it collapses every child
// failure onto 1 — so the binary is built once to a temp path and
// executed directly.

// podBin builds cmd/pod once per test binary and returns the path.
var podBin = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "pod-e2e-bin")
	if err != nil {
		return "", err
	}
	bin := filepath.Join(dir, "pod")
	cmd := exec.Command(
		"go", "build", "-buildvcs=false", "-o", bin, "./cmd/pod",
	)
	cmd.Dir = repoRoot()
	if out, buildErr := cmd.CombinedOutput(); buildErr != nil {
		return "", &buildError{out: string(out), err: buildErr}
	}
	return bin, nil
})

type buildError struct {
	out string
	err error
}

func (e *buildError) Error() string {
	return e.err.Error() + "\n" + e.out
}

// repoRoot walks up from this file to the directory holding go.mod.
func repoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		panic("e2e: cwd: " + err.Error())
	}
	for {
		if _, statErr := os.Stat(
			filepath.Join(dir, "go.mod"),
		); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			panic("e2e: go.mod not found")
		}
		dir = parent
	}
}

// podRunner executes the built binary inside one isolated environment:
// HOME and all four XDG roots point into a per-test dir and POD_*/KIT_*
// are scrubbed, so the state a case writes never reaches the
// developer's real data and never leaks between cases.
type podRunner struct {
	bin string
	env []string
}

func newPodRunner(t *testing.T) *podRunner {
	t.Helper()
	bin, err := podBin()
	if err != nil {
		t.Fatalf("build pod binary: %v", err)
	}

	home := t.TempDir()
	for _, sub := range []string{"xdg", "data", "state", "cache"} {
		if mkErr := os.MkdirAll(
			filepath.Join(home, sub), 0o750,
		); mkErr != nil {
			t.Fatalf("mkdir %s: %v", sub, mkErr)
		}
	}

	env := []string{}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch {
		case strings.HasPrefix(name, "POD_"),
			strings.HasPrefix(name, "KIT_"),
			strings.HasPrefix(name, "XDG_"),
			name == "HOME":
			continue
		}
		env = append(env, kv)
	}
	env = append(env,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, "xdg"),
		"XDG_DATA_HOME="+filepath.Join(home, "data"),
		"XDG_STATE_HOME="+filepath.Join(home, "state"),
		"XDG_CACHE_HOME="+filepath.Join(home, "cache"),
	)
	return &podRunner{bin: bin, env: env}
}

// run executes one pod invocation and reports its streams and the exit
// code the shell would observe.
func (r *podRunner) run(
	t *testing.T, args ...string,
) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command(r.bin, args...)
	cmd.Env = r.env
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()

	code := 0
	if err != nil {
		var ee *exec.ExitError
		if !asExitError(err, &ee) {
			t.Fatalf("pod %v: %v", args, err)
		}
		code = ee.ExitCode()
	}
	return out.String(), errb.String(), code
}

// mustRun fails the test when the invocation did not exit 0.
func (r *podRunner) mustRun(
	t *testing.T, args ...string,
) (stdout, stderr string) {
	t.Helper()
	out, errb, code := r.run(t, args...)
	if code != 0 {
		t.Fatalf("pod %v exited %d\nstdout:\n%s\nstderr:\n%s",
			args, code, out, errb)
	}
	return out, errb
}

func asExitError(err error, target **exec.ExitError) bool {
	ee, ok := err.(*exec.ExitError)
	if ok {
		*target = ee
	}
	return ok
}

// --- exit-code contract on the real binary ---------------------------

// The three refusals the computer-use surface owns, each asserted on
// the status a shell sees rather than on an in-process envelope.
func TestE2E_ComputerUseExitCodes(t *testing.T) {
	tests := []struct {
		name  string
		setup []string
		args  []string
		want  int
		// stderrHas is a fragment the corrective diagnostic must
		// carry, so a coincidental exit code cannot pass.
		stderrHas string
	}{
		{
			name: "unsupported provider is a usage error",
			args: []string{
				"create", "sandbox-rig",
				"--provider", "e2b", "--computer-use",
			},
			want:      2,
			stderrHas: "e2b",
		},
		{
			name: "viewer without the capability is a usage error",
			setup: []string{
				"create", "plain-rig", "--provider", "mock",
			},
			args:      []string{"launch", "viewer", "--pod", "plain-rig"},
			want:      2,
			stderrHas: "plain-rig",
		},
		{
			name: "viewer without a live stack is not-found",
			setup: []string{
				"create", "rig", "--provider", "mock",
				"--computer-use",
			},
			args:      []string{"launch", "viewer", "--pod", "rig"},
			want:      3,
			stderrHas: "rig",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newPodRunner(t)
			if len(tt.setup) > 0 {
				r.mustRun(t, tt.setup...)
			}

			stdout, stderr, code := r.run(t, tt.args...)
			if code != tt.want {
				t.Errorf("exit = %d, want %d\nstdout:\n%s\nstderr:\n%s",
					code, tt.want, stdout, stderr)
			}
			if !strings.Contains(stderr, tt.stderrHas) {
				t.Errorf("stderr must echo %q, got:\n%s",
					tt.stderrHas, stderr)
			}
			if strings.TrimSpace(stdout) != "" {
				t.Errorf("a refusal must write nothing to stdout, got:\n%s",
					stdout)
			}
		})
	}
}

// --- the capability survives the process boundary --------------------

// `create --computer-use` in one process, `show` in the next. This is
// the only way to prove the spec_json round trip end to end: an
// in-process test shares the repository object, so a capability that
// never reached SQLite would still read back. Here the second process
// has nothing but the database file.
//
// The lifecycle verbs cannot join this test: the mock adapter holds its
// pods in memory, so a second process finds no adapter-side pod to
// start. That is a property of the fixture, not of the feature — the
// in-process suite carries the multi-verb lifecycle.
func TestE2E_ComputerUseSurvivesProcessBoundary(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		want  string
		table string
	}{
		{
			name:  "declared",
			args:  []string{"--computer-use"},
			want:  "on",
			table: "computer-use:  on",
		},
		{
			name:  "not declared",
			want:  "off",
			table: "computer-use:  off",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newPodRunner(t)
			create := append(
				[]string{"create", "rig", "--provider", "mock"},
				tt.args...,
			)
			r.mustRun(t, create...)

			// Fresh process, same database file.
			stdout, stderr := r.mustRun(
				t, "show", "rig", "--format", "json",
			)
			var doc struct {
				Name        string `json:"name"`
				ComputerUse string `json:"computer_use"`
				ViewURL     string `json:"view_url"`
			}
			if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
				t.Fatalf("stdout is not JSON: %v\nstdout:\n%s\nstderr:\n%s",
					err, stdout, stderr)
			}
			if doc.Name != "rig" {
				t.Errorf("name = %q, want rig", doc.Name)
			}
			if doc.ComputerUse != tt.want {
				t.Errorf("computer_use = %q, want %q",
					doc.ComputerUse, tt.want)
			}
			// Nothing started a stack, so no process may claim one.
			if doc.ViewURL != "" {
				t.Errorf("view_url = %q, want empty with no session",
					doc.ViewURL)
			}

			tableOut, _ := r.mustRun(t, "show", "rig")
			if !strings.Contains(tableOut, tt.table) {
				t.Errorf("table view missing %q:\n%s",
					tt.table, tableOut)
			}
		})
	}
}

// A read leaf must not write. `show` on a computer-use pod reports the
// capability and nothing else reaches stderr — the display machinery
// stays asleep until a lifecycle verb wakes it.
func TestE2E_ShowIsSilentOnStderr(t *testing.T) {
	r := newPodRunner(t)
	r.mustRun(t, "create", "rig", "--provider", "mock", "--computer-use")

	stdout, stderr := r.mustRun(t, "show", "rig", "--format", "json")
	if strings.TrimSpace(stderr) != "" {
		t.Errorf("show wrote to stderr:\n%s", stderr)
	}
	if !json.Valid([]byte(stdout)) {
		t.Errorf("show stdout is not JSON:\n%s", stdout)
	}
}

// US-0121 scenario 7, end to end: `pod launch viewer --port` is not a
// knob. The forward is opened by `pod start` and pinned by
// `computer-use.port`, so a viewer-time port is rejected outright
// rather than accepted and ignored.
func TestE2E_ViewerPortFlagIsRejected(t *testing.T) {
	r := newPodRunner(t)
	r.mustRun(t, "create", "rig", "--provider", "mock", "--computer-use")

	stdout, stderr, code := r.run(
		t, "launch", "viewer", "--pod", "rig", "--port", "6090",
	)
	if code == 0 {
		t.Fatalf("--port was accepted:\nstdout:\n%s\nstderr:\n%s",
			stdout, stderr)
	}
	if !strings.Contains(stderr, "port") {
		t.Errorf("stderr does not name the rejected flag:\n%s", stderr)
	}
}
