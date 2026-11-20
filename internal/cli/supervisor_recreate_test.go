package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/runtime"
)

func boolp(b bool) *bool { return &b }

const (
	noteWord    = "older image"
	curNoteWord = "already current"
)

// runSplit runs a command keeping stdout and stderr apart.
func runSep(t *testing.T, e *supCLI, args ...string) (string, string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	e.app.Root.Cmd.SetOut(&out)
	e.app.Root.Cmd.SetErr(&errb)
	e.app.Root.Cmd.SetArgs(args)
	err := e.app.Root.Cmd.ExecuteContext(context.Background())
	return out.String(), errb.String(), err
}

// --- note when the reused container is outdated ---

func TestUpNotesOutdatedReusedContainer(t *testing.T) {
	cases := []struct {
		name     string
		outdated *bool
		note     bool
	}{
		{"outdated", boolp(true), true},
		{"current", boolp(false), false},
		{"unknown", nil, false},
	}
	for _, c := range cases {
		e := newSupCLI(t)
		e.mustRun(t, "create", "any", "--provider", "mock")
		e.sup.startOutdated = c.outdated
		out, errOut, err := runSep(t, e, "supervisor", "up", "any")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		has := strings.Contains(errOut, noteWord)
		if has != c.note {
			t.Errorf("%s: note present = %v, want %v\nstderr: %s", c.name, has, c.note, errOut)
		}
		if strings.Contains(out, noteWord) {
			t.Errorf("%s: note on stdout:\n%s", c.name, out)
		}
		if c.note {
			if n := strings.Count(errOut, "\n"); n != 1 {
				t.Errorf("note is %d lines, want exactly one:\n%s", n, errOut)
			}
			for _, w := range []string{"pod supervisor down", "pod stop", "--recreate"} {
				if !strings.Contains(errOut, w) {
					t.Errorf("note does not name %q: %s", w, errOut)
				}
			}
		}
	}
}

func TestUpNoteHonoursQuietAndNoHints(t *testing.T) {
	for _, flag := range []string{"--quiet", "--no-hints"} {
		e := newSupCLI(t)
		e.mustRun(t, "create", "any", "--provider", "mock")
		e.sup.startOutdated = boolp(true)
		_, errOut, err := runSep(t, e, "supervisor", "up", "any", flag)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(errOut, noteWord) {
			t.Errorf("%s did not silence the note: %s", flag, errOut)
		}
		// the flags are sticky between in-process runs
		_, _, _ = runSep(t, e, "supervisor", "up", "any", flag+"=false")
	}
}

func TestStartNotesOutdatedReusedContainer(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.mustRun(t, "stop", "on")
	e.sup.startOutdated = boolp(true)
	_, errOut, err := runSep(t, e, "start", "on")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut, noteWord) {
		t.Errorf("start printed no note: %s", errOut)
	}
}

// --- --recreate ---

func TestUpRecreateRemovesThenStarts(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	e.sup.recreate = runtime.RecreateResult{Existed: true, Outdated: boolp(true)}
	_, errOut, err := runSep(t, e, "supervisor", "up", "any", "--recreate")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(e.sup.calls, ","); got != "recreate any,start any" {
		t.Errorf("calls = %s, want recreate then start", got)
	}
	if strings.Contains(errOut, noteWord) || strings.Contains(errOut, curNoteWord) {
		t.Errorf("an outdated recreate needs no note: %s", errOut)
	}
}

func TestUpRecreateOfCurrentImageSaysSo(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	e.sup.recreate = runtime.RecreateResult{Existed: true, Outdated: boolp(false)}
	_, errOut, err := runSep(t, e, "supervisor", "up", "any", "--recreate")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(e.sup.calls, ","); got != "recreate any,start any" {
		t.Errorf("calls = %s: an explicit request must still recreate", got)
	}
	if !strings.Contains(errOut, curNoteWord) {
		t.Errorf("no already-current note: %s", errOut)
	}
}

func TestUpRecreateAbsentContainerNoCurrentNote(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	e.sup.recreate = runtime.RecreateResult{Existed: false}
	_, errOut, err := runSep(t, e, "supervisor", "up", "any", "--recreate")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(errOut, curNoteWord) {
		t.Errorf("note for a container that did not exist: %s", errOut)
	}
}

func TestUpRecreateRefusedWhileRunning(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	e.sup.recreateErr = &output.Error{Code: output.CodeConflict, Message: "running",
		SuggestedFix: "run `pod supervisor down` first", ExitCode: 4}
	_, _, err := runSep(t, e, "supervisor", "up", "any", "--recreate")
	if err == nil || exitCode(err) != 4 {
		t.Fatalf("err = %v exit %d, want conflict (4)", err, exitCode(err))
	}
	for _, c := range e.sup.calls {
		if strings.HasPrefix(c, "start") {
			t.Errorf("supervisor started after a refused recreate: %v", e.sup.calls)
		}
	}
}

func TestUpRecreateRuntimeUsageErrors(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	_, _, err := runSep(t, e, "supervisor", "up", "any", "--recreate", "--runtime", "devvm")
	if err == nil || exitCode(err) != 2 || !strings.Contains(err.Error(), "not supported") {
		t.Errorf("devvm: err = %v exit %d", err, exitCode(err))
	}
	_, _, err = runSep(t, e, "supervisor", "up", "any", "--recreate", "--runtime", "host")
	if err == nil || exitCode(err) != 2 {
		t.Errorf("host: err = %v exit %d", err, exitCode(err))
	}
	e.untouched(t, "unsupported runtime")
}

func TestUpRecreateDryRunTouchesNothing(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	e.sup.status = runtime.SupervisorStatus{Exists: true, Image: "sha256:old", ConfiguredImage: "sha256:new"}
	out := e.mustRun(t, "supervisor", "up", "any", "--recreate", "--dry-run", "--format", "json")
	for _, c := range e.sup.calls {
		if c != "status any" {
			t.Errorf("dry-run ran %q", c)
		}
	}
	if len(e.conn.Calls) != 0 {
		t.Errorf("dry-run executed on the host: %v", e.conn.Calls)
	}
	for _, w := range []string{"pod-any-hsd", "sha256:old", "sha256:new", "volumes kept"} {
		if !strings.Contains(out, w) {
			t.Errorf("plan lacks %q:\n%s", w, out)
		}
	}
}

func TestUpRecreateDryRunRefusesRunning(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	e.sup.status = runtime.SupervisorStatus{Exists: true, Running: true}
	_, _, err := runSep(t, e, "supervisor", "up", "any", "--recreate", "--dry-run")
	if err == nil || exitCode(err) != 4 {
		t.Errorf("err = %v exit %d, want conflict (4)", err, exitCode(err))
	}
}

func TestUpWithoutRecreateNeverRecreates(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	e.sup.startOutdated = boolp(true)
	e.mustRun(t, "supervisor", "up", "any")
	if got := strings.Join(e.sup.calls, ","); got != "start any" {
		t.Errorf("calls = %s", got)
	}
}

func TestStartRecreateOnPodWithoutSupervisorIsUsageError(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "plain", "--provider", "mock")
	e.mustRun(t, "stop", "plain")
	for _, args := range [][]string{
		{"start", "plain", "--recreate"},
		{"start", "plain", "--recreate", "--dry-run"},
	} {
		_, _, err := runSep(t, e, args...)
		if err == nil || exitCode(err) != 2 {
			t.Errorf("%v: err = %v exit %d, want usage (2)", args, err, exitCode(err))
		}
	}
	if got := e.sup.podStatus("plain"); got != "stopped" {
		t.Errorf("a refused start changed the pod: %q", got)
	}
	e.untouched(t, "usage error")
}

func TestStartRecreateRecreatesAfterAdapterStart(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.mustRun(t, "stop", "on")
	e.sup.calls, e.sup.statusAt = nil, nil
	e.sup.recreate = runtime.RecreateResult{Existed: true, Outdated: boolp(true)}
	if _, _, err := runSep(t, e, "start", "on", "--recreate"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(e.sup.calls, ","); got != "recreate on,start on" {
		t.Fatalf("calls = %s", got)
	}
	if e.sup.statusAt[0] != "running" {
		t.Errorf("recreate ran while the pod was %q, want after the adapter start", e.sup.statusAt[0])
	}
}

func TestStartRecreateRefusedWhileSupervisorRuns(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.mustRun(t, "stop", "on")
	e.sup.recreateErr = &output.Error{Code: output.CodeConflict, Message: "running",
		SuggestedFix: "run `pod supervisor down` first", ExitCode: 4}
	_, _, err := runSep(t, e, "start", "on", "--recreate=true")
	if err == nil || exitCode(err) != 4 {
		t.Fatalf("err = %v exit %d, want conflict (4)", err, exitCode(err))
	}
	var oe *output.Error
	if !errors.As(err, &oe) {
		t.Errorf("envelope lost: %v", err)
	}
}

func TestStartRecreateDryRunTouchesNothing(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.mustRun(t, "stop", "on")
	e.sup.calls, e.hits = nil, 0
	out := e.mustRun(t, "start", "on", "--recreate=true", "--dry-run", "--format", "json")
	e.untouched(t, "start --recreate --dry-run")
	for _, w := range []string{"pod-on-hsd", "volumes kept"} {
		if !strings.Contains(out, w) {
			t.Errorf("plan lacks %q:\n%s", w, out)
		}
	}
	if got := e.sup.podStatus("on"); got != "stopped" {
		t.Errorf("dry-run changed the pod: %q", got)
	}
}

func TestRecreateInCapabilities(t *testing.T) {
	app := testApp(t)
	var buf bytes.Buffer
	app.Root.Cmd.SetOut(&buf)
	app.Root.Cmd.SetArgs([]string{"capabilities", "--format", "json"})
	if err := app.Root.Cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Leaves []struct {
			Path       string `json:"path"`
			SideEffect string `json:"side_effect"`
			DryRun     bool   `json:"dry_run_supported"`
			Flags      []struct {
				Name string `json:"name"`
			} `json:"flags"`
		} `json:"leaves"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"pod supervisor up", "pod start"} {
		found := false
		for _, l := range doc.Leaves {
			if l.Path != path {
				continue
			}
			for _, f := range l.Flags {
				if f.Name == "recreate" {
					found = true
				}
			}
			if l.SideEffect != "write" || !l.DryRun {
				t.Errorf("%s = %+v, want write with dry-run", path, l)
			}
		}
		if !found {
			t.Errorf("%s does not list --recreate", path)
		}
	}
}
