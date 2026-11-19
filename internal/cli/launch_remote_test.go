package cli_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
)

// On the mock adapter every Exec succeeds, so the host runtime
// starts a session; the mock has no SSH transport, so nothing
// attaches and the attach command is reported instead.
func TestLaunchHarnessDefaultsToPodJSON(t *testing.T) {
	app := testApp(t)
	seedPod(t, app, "rig", false)

	out, err := run(t, app, "launch", "claude", "--pod", "rig",
		"--format", "json")
	if err != nil {
		t.Fatalf("launch claude: %v\n%s", err, out)
	}
	// run() merges stderr into the buffer; the document starts at
	// the first brace.
	doc := out[strings.Index(out, "{"):]
	var rep map[string]any
	if err := json.Unmarshal([]byte(doc), &rep); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	for k, want := range map[string]any{
		"pod": "rig", "tool": "claude", "runtime": "host",
		"session": "pod-rig-claude", "attached": false, "dry_run": false,
	} {
		if rep[k] != want {
			t.Errorf("%s = %v, want %v (%s)", k, rep[k], want, out)
		}
	}
	for _, k := range []string{"attach", "view", "reused"} {
		if _, ok := rep[k]; !ok {
			t.Errorf("json missing %q: %s", k, out)
		}
	}
}

func TestLaunchHarnessDryRunPlanNamesPod(t *testing.T) {
	app := testApp(t)
	seedPod(t, app, "rig", false)

	out, err := run(t, app, "launch", "codex", "--pod", "rig", "--dry-run")
	if err != nil {
		t.Fatalf("dry-run: %v\n%s", err, out)
	}
	for _, want := range []string{"agent on pod", "Select runtime", "pod-rig-codex"} {
		if !strings.Contains(out, want) {
			t.Errorf("plan missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Forward port") {
		t.Errorf("default plan must not be the local one:\n%s", out)
	}
}

func TestLaunchLocalDryRunKeepsLocalPlan(t *testing.T) {
	app, _ := viewApp(t)
	seedPod(t, app, "rig", false)

	// The local path resolves a model; the mock pod has none, so
	// it may error, but it must be the LOCAL path that ran.
	out, _ := run(t, app, "launch", "codex", "--pod", "rig",
		"--local", "--dry-run")
	if strings.Contains(out, "agent on pod") {
		t.Errorf("--local ran the pod-side path:\n%s", out)
	}
}

func TestLaunchRuntimeFlagForcesAndValidates(t *testing.T) {
	app := testApp(t)
	seedPod(t, app, "rig", false)

	_, err := run(t, app, "launch", "claude", "--pod", "rig",
		"--runtime", "nope", "--format", "json")
	var oe *output.Error
	if !errors.As(err, &oe) || oe.ExitCode != 2 {
		t.Fatalf("unknown runtime: want usage exit 2, got %v", err)
	}
	if !strings.Contains(oe.SuggestedFix, "host") {
		t.Errorf("fix should list runtimes: %q", oe.SuggestedFix)
	}

	// Registered but not yet shipped runtimes are unknown, not silent.
	_, err = run(t, app, "launch", "claude", "--pod", "rig",
		"--runtime", "devvm")
	if err == nil {
		t.Fatal("devvm is not registered yet; forcing it must fail")
	}

	out, err := run(t, app, "launch", "claude", "--pod", "rig",
		"--runtime", "host", "--format", "json")
	if err != nil {
		t.Fatalf("--runtime host: %v\n%s", err, out)
	}
}

func TestLaunchLocalAndRuntimeConflict(t *testing.T) {
	app := testApp(t)
	seedPod(t, app, "rig", false)
	_, err := run(t, app, "launch", "claude", "--pod", "rig",
		"--local", "--runtime", "host")
	var oe *output.Error
	if !errors.As(err, &oe) || oe.ExitCode != 2 {
		t.Fatalf("want usage exit 2, got %v", err)
	}
}

func TestLaunchHelpDocumentsRemoteDefault(t *testing.T) {
	app := testApp(t)
	out, err := run(t, app, "launch", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--local", "--runtime", "--detach", "ON the pod"} {
		if !strings.Contains(out, want) {
			t.Errorf("help missing %q", want)
		}
	}
}
