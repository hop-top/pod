package cli

import (
	"bytes"
	"context"
	"testing"
	"time"

	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/domain"
)

// Shared test doubles for the computer-use lifecycle: a driver
// recorder standing in for the real SSH-and-tunnel stack, an adapter
// wrapper that timestamps backend calls, and the App harness the verb
// tests drive. Kept apart from the assertions so each file states one
// thing: this one, what the fakes do; the others, what must be true.

// recordingDriver stands in for the real SSH-and-tunnel driver. Every
// lifecycle step is recorded rather than executed, so a test asserts on
// what the pod verbs asked for — which is the whole contract here —
// without a network, a pod, or the user's real state file.
type recordingDriver struct {
	Ups     int
	Downs   []computeruse.StopReason
	Reused  bool
	UpErr   error
	DownErr error
	// Sessions is the local session state the driver keeps, so a
	// test can assert destroy actually cleared it.
	Sessions map[string]computeruse.Session
	// OnDown runs at teardown time. A test uses it to observe the
	// world as the driver saw it — above all, whether the pod was
	// still up when its display was asked to come down.
	OnDown func()
}

func newRecordingDriver() *recordingDriver {
	return &recordingDriver{
		Sessions: map[string]computeruse.Session{},
	}
}

func (d *recordingDriver) Up(
	_ context.Context, pod *domain.Pod, _ domain.Connector,
) (computeruse.Session, bool, error) {
	if d.UpErr != nil {
		return computeruse.Session{}, false, d.UpErr
	}
	if sess, ok := d.Sessions[pod.ID]; ok {
		// A live stack is reused: no second start is issued, which
		// is what Ups counting proves.
		d.Reused = true
		return sess, true, nil
	}
	d.Ups++
	now := time.Now().UTC()
	sess := computeruse.Session{
		ID:        computeruse.NewSessionID(pod.ID, now),
		PodID:     pod.ID,
		PodName:   pod.Name,
		Mode:      computeruse.ModeGUI,
		LocalPort: 61080,
		Display:   1,
		StartedAt: now,
		LastSeen:  now,
	}
	d.Sessions[pod.ID] = sess
	return sess, false, nil
}

func (d *recordingDriver) Down(
	_ context.Context,
	pod *domain.Pod,
	_ domain.Connector,
	reason computeruse.StopReason,
) error {
	d.Downs = append(d.Downs, reason)
	if d.OnDown != nil {
		d.OnDown()
	}
	if d.DownErr != nil {
		return d.DownErr
	}
	delete(d.Sessions, pod.ID)
	return nil
}

// installDriver swaps the display-driver factory for the duration of a
// test and restores it after, so no test leaks a fake into the next.
// The installed factory never skips, which is what lets a mock pod —
// the only pod the CLI suite can create — exercise the lifecycle.
func installDriver(t *testing.T, d displayDriver) {
	t.Helper()
	prev := newDisplayDriver
	newDisplayDriver = func(resolvedConnector) (displayDriver, string, error) {
		return d, "", nil
	}
	t.Cleanup(func() { newDisplayDriver = prev })
}

// cuApp wires an App over a temp DB with the mock adapter, matching the
// CLI suite's own harness.
func cuApp(t *testing.T) *App {
	t.Helper()
	return New(testComponents(t))
}

// runCU runs a command against the app, returning the combined output
// the user would see. Stdout and stderr share a buffer because the
// display notes land on stderr and the verb's own result on stdout,
// and a test cares that both reached the user.
func runCU(t *testing.T, app *App, args ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	app.Root.Cmd.SetOut(&buf)
	app.Root.Cmd.SetErr(&buf)
	app.Root.Cmd.SetArgs(args)
	err := app.Root.Cmd.ExecuteContext(context.Background())
	return buf.String(), err
}

// createCU creates a pod with the computer-use capability through the
// CLI, which is the only path that persists the spec the verbs read.
func createCU(t *testing.T, app *App, name string) {
	t.Helper()
	if _, err := runCU(t, app,
		"create", name, "--provider", "mock", "--computer-use",
	); err != nil {
		t.Fatalf("create %q: %v", name, err)
	}
}

func createPlain(t *testing.T, app *App, name string) {
	t.Helper()
	if _, err := runCU(t, app,
		"create", name, "--provider", "mock",
	); err != nil {
		t.Fatalf("create %q: %v", name, err)
	}
}

// --- notes stay off stdout -----------------------------------------

// runSplit runs a command with stdout and stderr in separate buffers,
// so a test can prove the display notes never contaminate the
// structured document a JSON consumer parses off stdout.
func runSplit(
	t *testing.T, app *App, args ...string,
) (stdout, stderr string, err error) {
	t.Helper()
	var out, errb bytes.Buffer
	app.Root.Cmd.SetOut(&out)
	app.Root.Cmd.SetErr(&errb)
	app.Root.Cmd.SetArgs(args)
	execErr := app.Root.Cmd.ExecuteContext(context.Background())
	return out.String(), errb.String(), execErr
}

// --- ordering: teardown vs. the backend call ------------------------

// orderingAdapter wraps the mock adapter and appends a marker to a
// shared log for every lifecycle call, so a test can assert the order
// the display teardown and the backend call actually happened in.
type orderingAdapter struct {
	domain.Adapter
	log *[]string
}

func (a *orderingAdapter) Stop(ctx context.Context, id string) error {
	*a.log = append(*a.log, "adapter.Stop")
	return a.Adapter.Stop(ctx, id)
}

func (a *orderingAdapter) Destroy(
	ctx context.Context, id string, opts domain.DestroyOpts,
) error {
	*a.log = append(*a.log, "adapter.Destroy")
	return a.Adapter.Destroy(ctx, id, opts)
}
