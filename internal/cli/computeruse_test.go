package cli

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/domain"
)

// --- start brings the stack up -------------------------------------

func TestStartBringsDisplayUp(t *testing.T) {
	app := cuApp(t)
	drv := newRecordingDriver()
	installDriver(t, drv)
	createCU(t, app, "rig")

	out, err := runCU(t, app, "start", "rig")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if drv.Ups != 1 {
		t.Errorf("display starts = %d, want 1", drv.Ups)
	}
	if !strings.Contains(out, "started") {
		t.Errorf("start lost its own result: %q", out)
	}
	if !strings.Contains(out, "display stack up") {
		t.Errorf("start did not report the display: %q", out)
	}
	if !strings.Contains(out, "localhost:61080") {
		t.Errorf("start did not report the view URL: %q", out)
	}
}

// US-0123 scenario 2: a repeat start re-forwards onto the running
// stack. One Xvnc, never two.
func TestStartTwiceStartsOneStack(t *testing.T) {
	app := cuApp(t)
	drv := newRecordingDriver()
	installDriver(t, drv)
	createCU(t, app, "rig")

	for i := range 2 {
		if _, err := runCU(t, app, "start", "rig"); err != nil {
			t.Fatalf("start %d: %v", i+1, err)
		}
	}
	if drv.Ups != 1 {
		t.Fatalf("display starts = %d, want 1 — a second stack "+
			"was provisioned on top of the first", drv.Ups)
	}
	if !drv.Reused {
		t.Error("repeat start did not reuse the live stack")
	}
}

// The verb result must be identical across a reapply, matching the
// IdempotencyYes annotation start already carries.
func TestStartReapplyConverges(t *testing.T) {
	app := cuApp(t)
	installDriver(t, newRecordingDriver())
	createCU(t, app, "rig")

	first, err := runCU(t, app, "start", "rig")
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	second, err := runCU(t, app, "start", "rig")
	if err != nil {
		t.Fatalf("second start: %v", err)
	}
	if !strings.Contains(second, "reused") {
		t.Errorf("second start did not report reuse: %q", second)
	}
	if !strings.Contains(first, "started") ||
		!strings.Contains(second, "started") {
		t.Errorf("start result diverged:\n1: %q\n2: %q", first, second)
	}
}

// --- a failing display never fails the pod verb ---------------------

func TestStartSucceedsWhenDisplayFails(t *testing.T) {
	app := cuApp(t)
	drv := newRecordingDriver()
	drv.UpErr = errors.New("Xvnc: no such binary")
	installDriver(t, drv)
	createCU(t, app, "rig")

	out, err := runCU(t, app, "start", "rig")
	if err != nil {
		t.Fatalf("a failed display must not fail the start: %v", err)
	}
	if !strings.Contains(out, "started") {
		t.Errorf("start lost its own result: %q", out)
	}
	if !strings.Contains(out, "Xvnc: no such binary") {
		t.Errorf("failure was swallowed instead of surfaced: %q", out)
	}
}

func TestStopSucceedsWhenTeardownFails(t *testing.T) {
	app := cuApp(t)
	drv := newRecordingDriver()
	drv.DownErr = errors.New("ssh: connection refused")
	installDriver(t, drv)
	createCU(t, app, "rig")

	out, err := runCU(t, app, "stop", "rig")
	if err != nil {
		t.Fatalf("a failed teardown must not fail the stop: %v", err)
	}
	if !strings.Contains(out, "stopped") {
		t.Errorf("stop lost its own result: %q", out)
	}
	if !strings.Contains(out, "connection refused") {
		t.Errorf("failure was swallowed instead of surfaced: %q", out)
	}
}

// --- stop and destroy tear the stack down ---------------------------

func TestStopTearsDisplayDown(t *testing.T) {
	app := cuApp(t)
	drv := newRecordingDriver()
	installDriver(t, drv)
	createCU(t, app, "rig")

	if _, err := runCU(t, app, "start", "rig"); err != nil {
		t.Fatalf("start: %v", err)
	}
	out, err := runCU(t, app, "stop", "rig")
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if len(drv.Downs) != 1 {
		t.Fatalf("teardowns = %d, want 1", len(drv.Downs))
	}
	if drv.Downs[0] != computeruse.ReasonPodStopped {
		t.Errorf("reason = %q, want %q",
			drv.Downs[0], computeruse.ReasonPodStopped)
	}
	if !strings.Contains(out, "torn down") {
		t.Errorf("stop did not report teardown: %q", out)
	}
}

func TestDestroyTearsDownAndClearsSession(t *testing.T) {
	app := cuApp(t)
	drv := newRecordingDriver()
	installDriver(t, drv)
	createCU(t, app, "rig")

	if _, err := runCU(t, app, "start", "rig"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if len(drv.Sessions) != 1 {
		t.Fatalf("expected a recorded session before destroy, got %d",
			len(drv.Sessions))
	}
	if _, err := runCU(t, app, "destroy", "rig", "--force"); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if len(drv.Downs) != 1 {
		t.Fatalf("teardowns = %d, want 1", len(drv.Downs))
	}
	if drv.Downs[0] != computeruse.ReasonPodDestroyed {
		t.Errorf("reason = %q, want %q",
			drv.Downs[0], computeruse.ReasonPodDestroyed)
	}
	if len(drv.Sessions) != 0 {
		t.Errorf("destroy left %d viewer session(s) behind",
			len(drv.Sessions))
	}
}

// --- dry runs preview, and touch nothing ----------------------------

func TestDryRunsTouchNoDisplay(t *testing.T) {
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
			app := cuApp(t)
			drv := newRecordingDriver()
			installDriver(t, drv)
			createCU(t, app, "rig")

			if _, err := runCU(t, app, tt.args...); err != nil {
				t.Fatalf("%s --dry-run: %v", tt.name, err)
			}
			if drv.Ups != 0 || len(drv.Downs) != 0 {
				t.Fatalf("dry run acted: ups=%d downs=%v",
					drv.Ups, drv.Downs)
			}
		})
	}
}

// --- a pod without the capability is untouched ----------------------

func TestPlainPodNeverTouchesDisplay(t *testing.T) {
	tests := []struct {
		name string
		args [][]string
	}{
		{"start", [][]string{{"start", "plain"}}},
		{"stop", [][]string{{"stop", "plain"}}},
		{"destroy", [][]string{{"destroy", "plain", "--force"}}},
		{
			"full lifecycle",
			[][]string{
				{"start", "plain"},
				{"stop", "plain"},
				{"destroy", "plain", "--force"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := cuApp(t)
			drv := newRecordingDriver()
			installDriver(t, drv)
			createPlain(t, app, "plain")

			for _, args := range tt.args {
				out, err := runCU(t, app, args...)
				if err != nil {
					t.Fatalf("%v: %v", args, err)
				}
				if strings.Contains(out, "computer-use") {
					t.Errorf("%v mentioned computer-use on a "+
						"plain pod: %q", args, out)
				}
			}
			if drv.Ups != 0 || len(drv.Downs) != 0 {
				t.Fatalf("plain pod drove the display: "+
					"ups=%d downs=%v", drv.Ups, drv.Downs)
			}
		})
	}
}

// --- the skip decision -----------------------------------------------

func TestComputerUseSkipReason(t *testing.T) {
	cuPod := func() *domain.Pod {
		return &domain.Pod{
			Name: "rig",
			Spec: domain.PodSpec{
				Provider:    domain.ProviderMock,
				ComputerUse: true,
			},
		}
	}
	tests := []struct {
		name     string
		rc       resolvedConnector
		wantSkip bool
	}{
		{
			name: "capability off",
			rc: resolvedConnector{
				Pod:  &domain.Pod{Name: "plain"},
				Conn: &stubConnector{},
			},
		},
		{
			name:     "no pod",
			rc:       resolvedConnector{},
			wantSkip: false,
		},
		{
			name: "capability on, no forwarding transport",
			rc: resolvedConnector{
				Pod:  cuPod(),
				Conn: &stubConnector{},
			},
			wantSkip: true,
		},
		{
			name: "capability on, forwarding transport",
			rc: resolvedConnector{
				Pod: cuPod(),
				Conn: &stubConnector{
					ssh:      &domain.SSHConfig{Host: "h", User: "u"},
					forwards: true,
				},
			},
		},
		{
			// The docker shape: no SSH, but socat forwards. The
			// stack must be managed, not skipped.
			name: "capability on, forwards without ssh",
			rc: resolvedConnector{
				Pod:  cuPod(),
				Conn: &stubConnector{forwards: true},
			},
		},
		{
			// SSH alone no longer buys a display stack.
			name: "capability on, ssh but no forward",
			rc: resolvedConnector{
				Pod: cuPod(),
				Conn: &stubConnector{
					ssh: &domain.SSHConfig{Host: "h", User: "u"},
				},
			},
			wantSkip: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := computerUseSkipReason(tt.rc)
			if (got != "") != tt.wantSkip {
				t.Errorf("skip = %q, wantSkip = %v",
					got, tt.wantSkip)
			}
		})
	}
}

// --- notes stay off stdout -----------------------------------------

func TestDisplayNotesStayOffStdout(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"start", []string{"start", "rig", "--format", "json"}},
		{"stop", []string{"stop", "rig", "--format", "json"}},
		{
			"destroy",
			[]string{"destroy", "rig", "--force", "--format", "json"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := cuApp(t)
			installDriver(t, newRecordingDriver())
			createCU(t, app, "rig")

			stdout, stderr, err := runSplit(t, app, tt.args...)
			if err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}
			if !strings.Contains(stderr, "computer-use:") {
				t.Fatalf("%s emitted no display note at all "+
					"(stderr=%q)", tt.name, stderr)
			}
			if strings.Contains(stdout, "computer-use:") {
				t.Errorf("%s put a display note on stdout: %q",
					tt.name, stdout)
			}
			var doc map[string]any
			if jsonErr := json.Unmarshal(
				[]byte(stdout), &doc,
			); jsonErr != nil {
				t.Fatalf("%s stdout is not the structured "+
					"document: %v\n%s", tt.name, jsonErr, stdout)
			}
		})
	}
}

// --- ordering: teardown runs while the pod is still reachable -------

// The stop script runs on the pod, over the pod's own transport. Once
// the backend has stopped or released the pod there is nothing left to
// run it on, so teardown must precede the backend call — the orphaned
// display US-0123 exists to prevent is exactly what the other order
// produces.
func TestTeardownPrecedesBackendCall(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		after string
	}{
		{"stop", []string{"stop", "rig"}, "adapter.Stop"},
		{
			"destroy",
			[]string{"destroy", "rig", "--force"},
			"adapter.Destroy",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := cuApp(t)
			drv := newRecordingDriver()
			installDriver(t, drv)
			createCU(t, app, "rig")

			var log []string
			drv.OnDown = func() {
				log = append(log, "display.Down")
			}
			// Registering by provider replaces the mock in place,
			// so the verb dispatches through the recorder.
			app.Comp.Registry.Register(&orderingAdapter{
				Adapter: app.Comp.Registry.MustGet(
					domain.ProviderMock),
				log: &log,
			})

			if _, err := runCU(t, app, tt.args...); err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}

			di, bi := -1, -1
			for i, e := range log {
				switch e {
				case "display.Down":
					di = i
				case tt.after:
					bi = i
				}
			}
			if di < 0 {
				t.Fatalf("no display teardown in %v", log)
			}
			if bi < 0 {
				t.Fatalf("no %s in %v", tt.after, log)
			}
			if di > bi {
				t.Errorf("teardown ran after %s (%v) — the stop "+
					"script had no pod left to run on",
					tt.after, log)
			}

		})
	}
}
