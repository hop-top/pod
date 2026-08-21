package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
	kitdomain "hop.top/kit/go/runtime/domain"
	"hop.top/pod/internal/adapter/mock"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
)

// Integration coverage for the computer-use capability: the seams
// between the CLI verbs, the display driver, the pod repository, and
// the two output streams.
//
// The unit tests around each piece already pin its own behaviour. What
// they cannot see is what happens when a whole verb sequence runs
// against one pod: whether the capability the store gave back is the
// one create wrote, whether a note bound for stderr stayed off stdout
// while a JSON document was being rendered onto it, and whether a pod
// that never asked for a display is left entirely alone.
//
// Nothing here installs a seam. Every case drives the real wiring on
// the mock adapter, whose connector carries no SSH config — so every
// display step takes the documented skip-and-note path (ADR-014).

// runSplit executes a command against a given app and returns stdout
// and stderr separately.
//
// The suite's own `run` merges both into one buffer, which is right for
// asserting that a message appeared somewhere but useless for the
// question this file exists to answer: which stream did it appear on.
func runSplit(
	t *testing.T, app *cli.App, args ...string,
) (stdout, stderr string, err error) {
	t.Helper()
	var out, errb bytes.Buffer
	app.Root.Cmd.SetOut(&out)
	app.Root.Cmd.SetErr(&errb)
	app.Root.Cmd.SetArgs(args)
	execErr := app.Root.Cmd.ExecuteContext(context.Background())
	return out.String(), errb.String(), execErr
}

// dbBackedApp returns an app on a caller-supplied database path, so a
// second app can be opened on the same file.
func dbBackedApp(t *testing.T, dbPath string) *cli.App {
	t.Helper()
	comp, err := domain.Bootstrap(dbPath, nil, mock.New(nil, nil))
	if err != nil {
		t.Fatalf("bootstrap %s: %v", dbPath, err)
	}
	return cli.New(comp)
}

// storedPod reads a pod straight from the repository, which is the
// state the next verb will resolve.
func storedPod(t *testing.T, app *cli.App, name string) domain.Pod {
	t.Helper()
	all, err := app.Comp.Repo.List(context.Background(), kitdomain.Query{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, p := range all {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("pod %q not in the store", name)
	return domain.Pod{}
}

// podStatus is the persisted lifecycle status of a pod.
func podStatus(t *testing.T, app *cli.App, name string) domain.PodStatus {
	t.Helper()
	return storedPod(t, app, name).Status
}

// --- the capability crosses the store, not just a round trip --------

// A fresh App on the same database file reads the capability back. The
// in-process suite shares one repository object between verbs, so a
// capability that was never written to spec_json would still satisfy
// it; a second App shares nothing but the file.
func TestCapabilityPersistsAcrossAppInstances(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		want  bool
		shows string
	}{
		{
			name:  "declared",
			args:  []string{"--computer-use"},
			want:  true,
			shows: "computer-use:  on",
		},
		{
			name:  "not declared",
			want:  false,
			shows: "computer-use:  off",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "pods.db")

			writer := dbBackedApp(t, dbPath)
			args := append(
				[]string{"create", "rig", "--provider", "mock"},
				tt.args...,
			)
			if _, err := run(t, writer, args...); err != nil {
				t.Fatalf("create: %v", err)
			}

			reader := dbBackedApp(t, dbPath)
			if got := storedPod(
				t, reader, "rig",
			).Spec.ComputerUse; got != tt.want {
				t.Errorf("ComputerUse = %v, want %v", got, tt.want)
			}

			out, err := run(t, reader, "show", "rig")
			if err != nil {
				t.Fatalf("show on a fresh app: %v", err)
			}
			if !strings.Contains(out, tt.shows) {
				t.Errorf("show on a fresh app missing %q:\n%s",
					tt.shows, out)
			}
		})
	}
}

// --- stream discipline across the whole lifecycle --------------------

// Every computer-use verb on a mock pod emits a display note. The note
// is informational and belongs on stderr; stdout carries the verb's own
// structured result and must parse on its own (12fcc F2/F9).
//
// The four verbs run in sequence on one pod, so this also covers the
// case a per-verb test cannot: a note emitted while an earlier verb's
// document is still the thing a consumer is reading.
func TestJSONStdoutStaysParseableAcrossLifecycle(t *testing.T) {
	app := testApp(t)
	createCUPod(t, app, "rig")

	steps := []struct {
		name string
		args []string
		// key is a field the decoded document must carry, so an
		// empty object cannot pass for a rendered result.
		key string
	}{
		{"show", []string{"show", "rig", "--format", "json"}, "name"},
		{"start", []string{"start", "rig", "--format", "json"}, "name"},
		{"stop", []string{"stop", "rig", "--format", "json"}, "name"},
		{
			"destroy",
			[]string{"destroy", "rig", "--force", "--format", "json"},
			"destroyed",
		},
	}

	for _, step := range steps {
		stdout, stderr, err := runSplit(t, app, step.args...)
		if err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}

		var doc map[string]any
		if jsonErr := json.Unmarshal(
			[]byte(stdout), &doc,
		); jsonErr != nil {
			t.Fatalf(
				"%s: stdout is not JSON: %v\nstdout:\n%s\nstderr:\n%s",
				step.name, jsonErr, stdout, stderr,
			)
		}
		if _, ok := doc[step.key]; !ok {
			t.Errorf("%s: JSON document lost %q: %v",
				step.name, step.key, doc)
		}
		if strings.Contains(stdout, "computer-use:") {
			t.Errorf("%s: a display note reached stdout:\n%s",
				step.name, stdout)
		}

		// The mutating verbs really do emit a note, and it says why
		// the stack was skipped. Without this the check above would
		// pass on a build that stopped writing notes altogether.
		if step.name == "show" {
			continue
		}
		if !strings.Contains(stderr, "computer-use:") ||
			!strings.Contains(stderr, "skipped") {
			t.Errorf("%s: expected a skip note on stderr, got:\n%s",
				step.name, stderr)
		}
	}
}

// `show` is a read leaf: reporting the capability must not start,
// probe, or note anything.
func TestShowOnComputerUsePodWritesNothingToStderr(t *testing.T) {
	app := testApp(t)
	createCUPod(t, app, "rig")

	stdout, stderr, err := runSplit(t, app, "show", "rig")
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if strings.TrimSpace(stderr) != "" {
		t.Errorf("show wrote to stderr:\n%s", stderr)
	}
	if !strings.Contains(stdout, "computer-use:  on") {
		t.Errorf("show must still report the capability:\n%s", stdout)
	}
}

// --- lifecycle state stays consistent --------------------------------

// The display stack never decides the pod verb's outcome (ADR-014), so
// the persisted status after each verb is exactly what it would be
// without the capability.
func TestLifecycleStateConsistentOnComputerUsePod(t *testing.T) {
	app := testApp(t)
	createCUPod(t, app, "rig")

	if got := podStatus(t, app, "rig"); got != domain.StatusRunning {
		t.Fatalf("after create, status = %v, want running", got)
	}

	steps := []struct {
		args []string
		want domain.PodStatus
	}{
		{[]string{"stop", "rig"}, domain.StatusStopped},
		{[]string{"start", "rig"}, domain.StatusRunning},
		{[]string{"stop", "rig"}, domain.StatusStopped},
		{[]string{"start", "rig"}, domain.StatusRunning},
	}
	for _, step := range steps {
		if _, err := run(t, app, step.args...); err != nil {
			t.Fatalf("%v: %v", step.args, err)
		}
		if got := podStatus(t, app, "rig"); got != step.want {
			t.Errorf("after %v, status = %v, want %v",
				step.args, got, step.want)
		}
	}

	if _, err := run(t, app, "destroy", "rig", "--force"); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if got := podStatus(t, app, "rig"); got != domain.StatusDestroyed {
		t.Errorf("after destroy, status = %v, want destroyed", got)
	}
}

// --- idempotence -----------------------------------------------------

// A repeat `start` converges: same status, same reported result, and no
// second pod row. `start` declares itself idempotent to kit, so this is
// the behavioural half of that declaration (12fcc F7).
func TestRepeatStartConverges(t *testing.T) {
	app := testApp(t)
	createCUPod(t, app, "rig")

	first, firstErr, err := runSplit(t, app, "start", "rig")
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	second, secondErr, err := runSplit(t, app, "start", "rig")
	if err != nil {
		t.Fatalf("second start: %v", err)
	}

	if first != second {
		t.Errorf("repeat start changed its result:\n%q\nvs\n%q",
			first, second)
	}
	if firstErr != secondErr {
		t.Errorf("repeat start changed its note:\n%q\nvs\n%q",
			firstErr, secondErr)
	}
	if got := podStatus(t, app, "rig"); got != domain.StatusRunning {
		t.Errorf("status after repeat start = %v, want running", got)
	}

	// One pod, not two: a second start must not mint a second row.
	out, err := run(t, app, "ps")
	if err != nil {
		t.Fatalf("ps: %v", err)
	}
	if n := strings.Count(out, "rig"); n != 1 {
		t.Errorf("ps names the pod %d times, want 1:\n%s", n, out)
	}
}

// A repeat `destroy` is a resolution failure, not a crash, and the pod
// stays destroyed. Idempotency on a destructive verb means the second
// call cannot make things worse.
func TestRepeatDestroyLeavesPodDestroyed(t *testing.T) {
	app := testApp(t)
	createCUPod(t, app, "rig")

	if _, err := run(t, app, "destroy", "rig", "--force"); err != nil {
		t.Fatalf("first destroy: %v", err)
	}
	if _, err := run(t, app, "destroy", "rig", "--force"); err != nil {
		// A second destroy may refuse; it may not panic, and it may
		// not resurrect the pod.
		envelope(t, err)
	}
	if got := podStatus(t, app, "rig"); got != domain.StatusDestroyed {
		t.Errorf("status after repeat destroy = %v, want destroyed", got)
	}
}

// --- the pod that never asked for a display --------------------------

// Nothing in the feature may touch a pod created without the flag. One
// pod, every verb, in sequence: no note on either stream, no view_url
// in the JSON document, and `launch viewer` refuses with the corrective
// envelope rather than half-opening something.
func TestPlainPodUntouchedByEveryVerb(t *testing.T) {
	app, opener := viewApp(t)
	seedPod(t, app, "plain", false)

	steps := [][]string{
		{"show", "plain", "--format", "json"},
		{"start", "plain", "--format", "json"},
		{"stop", "plain", "--format", "json"},
		{"destroy", "plain", "--force", "--format", "json"},
	}
	for _, args := range steps {
		stdout, stderr, err := runSplit(t, app, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if strings.Contains(stderr, "computer-use") ||
			strings.Contains(stdout, "computer-use") {
			t.Errorf("%v touched the display on a plain pod:\n"+
				"stdout:\n%s\nstderr:\n%s", args, stdout, stderr)
		}

		var doc map[string]any
		if jsonErr := json.Unmarshal(
			[]byte(stdout), &doc,
		); jsonErr != nil {
			t.Fatalf("%v: stdout is not JSON: %v\n%s",
				args, jsonErr, stdout)
		}
		if url, ok := doc["view_url"]; ok && url != "" {
			t.Errorf("%v reported a view_url on a plain pod: %v",
				args, url)
		}
	}

	if len(opener.urls) != 0 {
		t.Fatalf("the lifecycle opened a browser: %v", opener.urls)
	}
}

// The corrective envelope on the plain pod, asserted after a full
// lifecycle rather than on a freshly created one: the refusal is a
// property of the spec, not of how recently the pod was made.
func TestLaunchViewerRefusesPlainPodAfterLifecycle(t *testing.T) {
	app, opener := viewApp(t)
	seedPod(t, app, "plain", false)

	for _, args := range [][]string{
		{"stop", "plain"},
		{"start", "plain"},
	} {
		if _, err := run(t, app, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}

	_, err := run(t, app, "launch", "viewer", "--pod", "plain")
	env := envelope(t, err)
	if env.Code != output.CodeUsage || env.ExitCode != 2 {
		t.Fatalf("envelope = %+v, want USAGE/2", env)
	}
	if !strings.Contains(env.SuggestedFix, "--computer-use") {
		t.Errorf("fix %q must point at `pod create --computer-use`",
			env.SuggestedFix)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("refusal opened a browser: %v", opener.urls)
	}
}

// The plan shape of a dry run is already pinned elsewhere. What is not
// is the stream it arrives on: a preview on a plain pod must leave
// stderr completely empty, so a `--dry-run --format json` consumer sees
// a clean pair.
func TestPlainPodDryRunIsSilent(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"start", []string{"start", "plain", "--dry-run"}},
		{"stop", []string{"stop", "plain", "--dry-run"}},
		{"destroy", []string{"destroy", "plain", "--dry-run"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := testApp(t)
			if _, err := run(t, app,
				"create", "plain", "--provider", "mock",
			); err != nil {
				t.Fatalf("create: %v", err)
			}

			args := append(append([]string{}, tt.args...),
				"--format", "json")
			stdout, stderr, err := runSplit(t, app, args...)
			if err != nil {
				t.Fatalf("%s --dry-run: %v", tt.name, err)
			}
			if strings.TrimSpace(stderr) != "" {
				t.Errorf("%s --dry-run wrote to stderr:\n%s",
					tt.name, stderr)
			}
			if strings.Contains(stdout, "display:") {
				t.Errorf("%s --dry-run planned a display effect:\n%s",
					tt.name, stdout)
			}
			if !json.Valid([]byte(stdout)) {
				t.Errorf("%s --dry-run stdout is not JSON:\n%s",
					tt.name, stdout)
			}
		})
	}
}

// The same on a pod that does declare the capability. A preview
// touches nothing, so it must reach no transport and therefore emit no
// note — the plan names the display effect on stdout instead.
func TestComputerUseDryRunIsSilentOnStderr(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"start", []string{"start", "rig", "--dry-run"}},
		{"stop", []string{"stop", "rig", "--dry-run"}},
		{"destroy", []string{"destroy", "rig", "--dry-run"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := testApp(t)
			createCUPod(t, app, "rig")

			args := append(append([]string{}, tt.args...),
				"--format", "json")
			stdout, stderr, err := runSplit(t, app, args...)
			if err != nil {
				t.Fatalf("%s --dry-run: %v", tt.name, err)
			}
			if strings.TrimSpace(stderr) != "" {
				t.Errorf("%s --dry-run wrote to stderr:\n%s",
					tt.name, stderr)
			}
			if !strings.Contains(stdout, "display:rig") {
				t.Errorf("%s --dry-run omitted the display effect:\n%s",
					tt.name, stdout)
			}
			if !json.Valid([]byte(stdout)) {
				t.Errorf("%s --dry-run stdout is not JSON:\n%s",
					tt.name, stdout)
			}

			// A preview writes nothing: the pod is untouched.
			if got := podStatus(t, app, "rig"); got != domain.StatusRunning {
				t.Errorf("%s --dry-run changed status to %v",
					tt.name, got)
			}
		})
	}
}
