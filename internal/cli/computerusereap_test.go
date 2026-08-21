package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/config"
	"hop.top/pod/internal/launch"
)

// Pod has no daemon, so `pod start` is what enforces the idle timeout.
// These tests pin that: the sweep runs, it is handed the configured
// timeout, it reports what it did on stderr, and it never decides
// whether the start succeeded (US-0123 scenarios 3 and 4).

// recordingSweeper stands in for the real store-and-SSH reaper.
type recordingSweeper struct {
	Calls    []time.Duration
	Result   computeruse.ReapResult
	Err      error
	BuildErr error
}

func (s *recordingSweeper) Reap(
	_ context.Context, timeout time.Duration,
) (computeruse.ReapResult, error) {
	s.Calls = append(s.Calls, timeout)
	return s.Result, s.Err
}

// installSweeper swaps the reaper factory for one test and restores it
// after, so no fake leaks into the next.
func installSweeper(t *testing.T, s *recordingSweeper) {
	t.Helper()
	prev := newIdleSweeper
	newIdleSweeper = func(*App) (idleSweeper, error) {
		if s.BuildErr != nil {
			return nil, s.BuildErr
		}
		return s, nil
	}
	t.Cleanup(func() { newIdleSweeper = prev })
}

// setIdleTimeout pins computer-use.idle-timeout for one test against a
// redirected config root, so nothing reads or writes the real file.
func setIdleTimeout(t *testing.T, seconds string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := config.Set(
		config.KeyComputerUseIdleTimeout, seconds,
	); err != nil {
		t.Fatalf("set idle-timeout %q: %v", seconds, err)
	}
}

// `pod start` sweeps, and hands the reaper the configured timeout
// rather than a guess of its own.
func TestStartSweepsIdleViewers(t *testing.T) {
	setIdleTimeout(t, "900")
	sweeper := &recordingSweeper{
		Result: computeruse.ReapResult{Reaped: []string{"stale"}},
	}
	installSweeper(t, sweeper)

	app := cuApp(t)
	drv := newRecordingDriver()
	installDriver(t, drv)
	createCU(t, app, "rig")

	out, err := runCU(t, app, "start", "rig")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if len(sweeper.Calls) != 1 {
		t.Fatalf("sweeps = %d, want 1", len(sweeper.Calls))
	}
	if sweeper.Calls[0] != 15*time.Minute {
		t.Errorf("swept with %v, want 15m from the config",
			sweeper.Calls[0])
	}
	if !strings.Contains(out, "stale") {
		t.Errorf("sweep did not report the pod it reaped: %q", out)
	}
	if !strings.Contains(out, string(computeruse.ReasonIdleTimeout)) {
		t.Errorf("sweep did not name the idle_timeout reason: %q", out)
	}
}

// A zero timeout is the documented "off" value: nothing is swept at
// all, so a viewer the user left open on purpose survives.
func TestStartDoesNotSweepWhenTimeoutIsZero(t *testing.T) {
	setIdleTimeout(t, "0")
	sweeper := &recordingSweeper{}
	installSweeper(t, sweeper)

	app := cuApp(t)
	installDriver(t, newRecordingDriver())
	createCU(t, app, "rig")

	if _, err := runCU(t, app, "start", "rig"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if len(sweeper.Calls) != 0 {
		t.Fatalf("swept %v with the timeout off", sweeper.Calls)
	}
}

// A pod without computer-use still sweeps: the idle viewer that needs
// reaping belongs to some other pod, and this is the verb walking past.
func TestStartSweepsEvenOnAPlainPod(t *testing.T) {
	setIdleTimeout(t, "600")
	sweeper := &recordingSweeper{}
	installSweeper(t, sweeper)

	app := cuApp(t)
	installDriver(t, newRecordingDriver())
	createPlain(t, app, "plain")

	if _, err := runCU(t, app, "start", "plain"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if len(sweeper.Calls) != 1 {
		t.Fatalf("sweeps = %d, want 1", len(sweeper.Calls))
	}
}

// A failing sweep is a note, never the verb's error. Reaping someone
// else's stale viewer must not stop this pod from starting.
func TestStartSucceedsWhenSweepFails(t *testing.T) {
	setIdleTimeout(t, "600")
	sweeper := &recordingSweeper{Err: errors.New("state file corrupt")}
	installSweeper(t, sweeper)

	app := cuApp(t)
	installDriver(t, newRecordingDriver())
	createCU(t, app, "rig")

	out, err := runCU(t, app, "start", "rig")
	if err != nil {
		t.Fatalf("a failing sweep failed the start: %v", err)
	}
	if !strings.Contains(out, "started") {
		t.Errorf("start lost its own result: %q", out)
	}
	if !strings.Contains(out, "state file corrupt") {
		t.Errorf("sweep failure was swallowed: %q", out)
	}
}

// A reaper that cannot even be built is silent: there is no local
// session state to sweep, which is not a condition worth a line.
func TestStartSucceedsWhenSweeperCannotBeBuilt(t *testing.T) {
	setIdleTimeout(t, "600")
	installSweeper(t, &recordingSweeper{
		BuildErr: errors.New("no state dir"),
	})

	app := cuApp(t)
	installDriver(t, newRecordingDriver())
	createCU(t, app, "rig")

	if _, err := runCU(t, app, "start", "rig"); err != nil {
		t.Fatalf("an unbuildable sweeper failed the start: %v", err)
	}
}

// Skips and per-pod failures reach the user rather than vanishing: an
// idle stack that could not be torn down is exactly what US-0123
// exists to keep visible.
func TestStartReportsSweepSkipsAndErrors(t *testing.T) {
	setIdleTimeout(t, "600")
	installSweeper(t, &recordingSweeper{
		Result: computeruse.ReapResult{
			Skipped: []string{"unreachable"},
			Errs:    []error{errors.New("teardown refused")},
		},
	})

	app := cuApp(t)
	installDriver(t, newRecordingDriver())
	createCU(t, app, "rig")

	out, err := runCU(t, app, "start", "rig")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if !strings.Contains(out, "unreachable") {
		t.Errorf("skipped pod not reported: %q", out)
	}
	if !strings.Contains(out, "teardown refused") {
		t.Errorf("per-pod failure not reported: %q", out)
	}
}

// Sweep notes are notes: they land on stderr so the structured
// document a JSON consumer parses off stdout stays clean.
func TestSweepNotesStayOffStdout(t *testing.T) {
	setIdleTimeout(t, "600")
	installSweeper(t, &recordingSweeper{
		Result: computeruse.ReapResult{Reaped: []string{"stale"}},
	})

	app := cuApp(t)
	installDriver(t, newRecordingDriver())
	createCU(t, app, "rig")

	stdout, stderr, err := runSplit(t, app,
		"start", "rig", "--format", "json")
	if err != nil {
		t.Fatalf("start --format json: %v", err)
	}
	if strings.Contains(stdout, "stale") {
		t.Errorf("sweep note contaminated stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "stale") {
		t.Errorf("sweep note did not reach stderr: %q", stderr)
	}
}

// US-0123 scenario 4: once the idle sweep has cleared a pod's record,
// the next start provisions a fresh stack rather than reusing a stack
// that is no longer there.
func TestStartAfterIdleReapProvisionsFreshStack(t *testing.T) {
	setIdleTimeout(t, "600")
	drv := newRecordingDriver()
	installDriver(t, drv)

	// The sweep clears the driver's recorded session, which is what
	// the real reaper does to the store.
	sweeper := &recordingSweeper{}
	prev := newIdleSweeper
	newIdleSweeper = func(*App) (idleSweeper, error) {
		return &clearingSweeper{inner: sweeper, drv: drv}, nil
	}
	t.Cleanup(func() { newIdleSweeper = prev })

	app := cuApp(t)
	createCU(t, app, "rig")

	if _, err := runCU(t, app, "start", "rig"); err != nil {
		t.Fatalf("first start: %v", err)
	}
	if drv.Ups != 1 {
		t.Fatalf("first start: ups = %d, want 1", drv.Ups)
	}

	// The viewer goes idle; the next start sweeps it away first.
	sweeper.Result = computeruse.ReapResult{Reaped: []string{"rig"}}

	if _, err := runCU(t, app, "start", "rig"); err != nil {
		t.Fatalf("second start: %v", err)
	}
	if drv.Ups != 2 {
		t.Fatalf("ups = %d, want 2 — the reaped stack was reused "+
			"instead of restarted", drv.Ups)
	}
}

// clearingSweeper drops the driver's session for every pod it reaps,
// standing in for the real reaper's store Delete.
type clearingSweeper struct {
	inner *recordingSweeper
	drv   *recordingDriver
}

func (s *clearingSweeper) Reap(
	ctx context.Context, timeout time.Duration,
) (computeruse.ReapResult, error) {
	res, err := s.inner.Reap(ctx, timeout)
	for _, name := range res.Reaped {
		for id, sess := range s.drv.Sessions {
			if sess.PodName == name {
				delete(s.drv.Sessions, id)
			}
		}
	}
	return res, err
}

// --- the display-scope note is wired to stderr ------------------------

// A local agent cannot draw on the pod's framebuffer, and the launcher
// says so. The note is only useful if the CLI actually gives the
// service somewhere to say it, and only safe if that somewhere is
// stderr — stdout carries the structured document a JSON consumer
// parses (US-0121 scenario 5).
func TestLaunchServiceWiresTheDisplayNoteToStderr(t *testing.T) {
	app := cuApp(t)

	var out, errb bytes.Buffer
	cmd := app.Root.Cmd
	cmd.SetOut(&out)
	cmd.SetErr(&errb)

	svc := app.launchService(cmd)
	if svc.Note == nil {
		t.Fatal("launch service has no note sink; the display-scope " +
			"limitation would never reach the user")
	}
	svc.Note(launch.DisplayScopeNote+"\n", "claude", ":1")

	if strings.Contains(out.String(), "cannot draw on it") {
		t.Errorf("note contaminated stdout: %q", out.String())
	}
	if !strings.Contains(errb.String(), "cannot draw on it") {
		t.Errorf("note did not reach stderr: %q", errb.String())
	}
	if !strings.Contains(errb.String(), "claude") {
		t.Errorf("note lost the tool name: %q", errb.String())
	}
}

// --- the production reap teardown ------------------------------------

// reapTeardown is the glue between the reaper, which knows only
// sessions, and the pod verbs, which know how to reach a pod. Its whole
// contract is which failures keep a record and which do not.

// A session naming a pod that no longer exists must skip, never fail:
// a sweep that treats an unknown pod as an error would report a
// teardown problem for a pod that is simply gone, and — worse — the
// reaper would drop the record on a genuine failure it should retry.
func TestReapTeardownSkipsUnknownPod(t *testing.T) {
	app := cuApp(t)
	err := app.reapTeardown(
		context.Background(),
		computeruse.Session{
			ID: "ses_ghost", PodID: "ghost-id", PodName: "ghost",
		},
	)
	if !errors.Is(err, computeruse.ErrSkipReap) {
		t.Fatalf("err = %v, want ErrSkipReap for a pod that is gone", err)
	}
}

// A pod whose transport cannot carry a display has no stack to tear
// down. That is a fact about the adapter, so it skips too — and the
// mock adapter every CLI test runs on is exactly that shape.
func TestReapTeardownSkipsPodWithoutATransport(t *testing.T) {
	app := cuApp(t)
	createCU(t, app, "mocky")

	// The real driver factory reports the mock pod as skippable.
	err := app.reapTeardown(
		context.Background(),
		computeruse.Session{
			ID: "ses_mocky", PodID: "mocky-id", PodName: "mocky",
		},
	)
	if !errors.Is(err, computeruse.ErrSkipReap) {
		t.Fatalf("err = %v, want ErrSkipReap for a pod with no "+
			"SSH transport", err)
	}
}

// A reachable pod is torn down for real, with the idle_timeout reason
// the stopped event has to carry.
func TestReapTeardownTearsDownWithIdleReason(t *testing.T) {
	app := cuApp(t)
	drv := newRecordingDriver()
	installDriver(t, drv)
	createCU(t, app, "rig")

	if err := app.reapTeardown(
		context.Background(),
		computeruse.Session{
			ID: "ses_rig", PodID: "rig-id", PodName: "rig",
		},
	); err != nil {
		t.Fatalf("reapTeardown: %v", err)
	}
	if len(drv.Downs) != 1 {
		t.Fatalf("teardowns = %d, want 1", len(drv.Downs))
	}
	if drv.Downs[0] != computeruse.ReasonIdleTimeout {
		t.Errorf("reason = %q, want %q",
			drv.Downs[0], computeruse.ReasonIdleTimeout)
	}
}

// A driver that genuinely failed to tear the stack down is a real
// error, not a skip: the reaper must keep the record AND report it,
// which is a different outcome from a pod it never reached.
func TestReapTeardownReportsARealFailure(t *testing.T) {
	app := cuApp(t)
	drv := newRecordingDriver()
	drv.DownErr = errors.New("ssh: connection refused")
	installDriver(t, drv)
	createCU(t, app, "rig")

	err := app.reapTeardown(
		context.Background(),
		computeruse.Session{
			ID: "ses_rig", PodID: "rig-id", PodName: "rig",
		},
	)
	if err == nil {
		t.Fatal("reapTeardown hid a failing teardown")
	}
	if errors.Is(err, computeruse.ErrSkipReap) {
		t.Errorf("a real teardown failure was reported as a skip: %v", err)
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("error lost the cause: %v", err)
	}
}
