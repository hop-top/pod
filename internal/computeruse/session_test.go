package computeruse

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testStore(t *testing.T) *SessionStore {
	t.Helper()
	return &SessionStore{
		Path: filepath.Join(t.TempDir(), StateFileName),
	}
}

var baseTime = time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)

func guiSession(podID string, started time.Time) Session {
	return Session{
		ID:         NewSessionID(podID, started),
		PodID:      podID,
		PodName:    podID + "-name",
		Mode:       ModeGUI,
		LocalPort:  16080,
		RemotePort: DefaultWebPort,
		Display:    DefaultDisplay,
		StartedAt:  started,
		LastSeen:   started,
	}
}

func TestSessionRoundTrip(t *testing.T) {
	store := testStore(t)
	want := guiSession("pod-1", baseTime)

	if err := store.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := store.Get("pod-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != want {
		t.Errorf("Get = %+v, want %+v", got, want)
	}
	if url := got.ViewURL(); url != "http://localhost:16080/vnc.html" {
		t.Errorf("ViewURL = %q", url)
	}
}

// TestSessionSurvivesANewStore is the point of persisting at all: the
// forward outlives the command that opened it, so a later invocation
// must find the session a previous process wrote.
func TestSessionSurvivesANewStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), StateFileName)
	writer := &SessionStore{Path: path}
	want := guiSession("pod-1", baseTime)

	if err := writer.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reader := &SessionStore{Path: path}
	got, err := reader.Get("pod-1")
	if err != nil {
		t.Fatalf("Get from a fresh store: %v", err)
	}
	if !got.StartedAt.Equal(want.StartedAt) {
		t.Errorf("StartedAt = %v, want %v",
			got.StartedAt, want.StartedAt)
	}
	if got.LocalPort != want.LocalPort || got.PodName != want.PodName {
		t.Errorf("session = %+v, want %+v", got, want)
	}
}

// TestSaveReplacesSessionForSamePod: one pod carries one viewer, so a
// second save must overwrite rather than accumulate a second record
// pointing at a competing forward.
func TestSaveReplacesSessionForSamePod(t *testing.T) {
	store := testStore(t)
	first := guiSession("pod-1", baseTime)
	if err := store.Save(first); err != nil {
		t.Fatalf("Save first: %v", err)
	}

	second := guiSession("pod-1", baseTime.Add(time.Hour))
	second.LocalPort = 17000
	if err := store.Save(second); err != nil {
		t.Fatalf("Save second: %v", err)
	}

	all, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("sessions = %d, want 1: %+v", len(all), all)
	}
	if all[0].LocalPort != 17000 {
		t.Errorf("LocalPort = %d, want the replacement 17000",
			all[0].LocalPort)
	}
}

func TestSaveRejectsIncompleteSessions(t *testing.T) {
	store := testStore(t)
	tests := []struct {
		name string
		sess Session
	}{
		{"no id", Session{PodID: "pod-1"}},
		{"no pod id", Session{ID: "ses_1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := store.Save(tt.sess); err == nil {
				t.Error("Save succeeded, want an error")
			}
		})
	}
}

func TestGetMissingSession(t *testing.T) {
	store := testStore(t)
	if _, err := store.Get("nope"); !errors.Is(err, ErrNoSession) {
		t.Errorf("err = %v, want ErrNoSession", err)
	}
}

func TestListEmptyAndOrdered(t *testing.T) {
	store := testStore(t)

	all, err := store.List()
	if err != nil {
		t.Fatalf("List on a missing file: %v", err)
	}
	if len(all) != 0 {
		t.Errorf("sessions = %d on a missing file, want 0", len(all))
	}

	// Saved out of order; List must return them by start time.
	later := guiSession("pod-2", baseTime.Add(time.Hour))
	earlier := guiSession("pod-1", baseTime)
	if err := store.Save(later); err != nil {
		t.Fatalf("Save later: %v", err)
	}
	if err := store.Save(earlier); err != nil {
		t.Fatalf("Save earlier: %v", err)
	}

	all, err = store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("sessions = %d, want 2", len(all))
	}
	if all[0].PodID != "pod-1" || all[1].PodID != "pod-2" {
		t.Errorf("order = %s,%s, want pod-1,pod-2",
			all[0].PodID, all[1].PodID)
	}
}

func TestListRejectsCorruptState(t *testing.T) {
	store := testStore(t)
	if err := os.WriteFile(
		store.Path, []byte("{not json"), 0o600,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := store.List(); err == nil {
		t.Error("List succeeded on corrupt state, want an error")
	}
}

func TestDelete(t *testing.T) {
	store := testStore(t)
	if err := store.Save(guiSession("pod-1", baseTime)); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := store.Save(guiSession("pod-2", baseTime)); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if err := store.Delete("pod-1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Get("pod-1"); !errors.Is(err, ErrNoSession) {
		t.Errorf("pod-1 still present: %v", err)
	}
	if _, err := store.Get("pod-2"); err != nil {
		t.Errorf("Delete removed the wrong session: %v", err)
	}

	// Teardown converges: deleting nothing is not a failure.
	if err := store.Delete("pod-1"); err != nil {
		t.Errorf("second Delete: %v", err)
	}
	if err := store.Delete("never-existed"); err != nil {
		t.Errorf("Delete of an unknown pod: %v", err)
	}
}

func TestTouch(t *testing.T) {
	store := testStore(t)
	if err := store.Save(guiSession("pod-1", baseTime)); err != nil {
		t.Fatalf("Save: %v", err)
	}

	beat := baseTime.Add(30 * time.Minute)
	if err := store.Touch("pod-1", beat); err != nil {
		t.Fatalf("Touch: %v", err)
	}

	got, err := store.Get("pod-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !got.LastSeen.Equal(beat) {
		t.Errorf("LastSeen = %v, want %v", got.LastSeen, beat)
	}
	if !got.StartedAt.Equal(baseTime) {
		t.Errorf("Touch moved StartedAt to %v", got.StartedAt)
	}

	if err := store.Touch("nope", beat); !errors.Is(
		err, ErrNoSession,
	) {
		t.Errorf("Touch of an unknown pod: %v, want ErrNoSession",
			err)
	}
}

func TestIdleSince(t *testing.T) {
	now := baseTime.Add(2 * time.Hour)
	timeout := 30 * time.Minute

	fresh := guiSession("fresh", baseTime)
	fresh.LastSeen = now.Add(-time.Minute)

	stale := guiSession("stale", baseTime)
	stale.LastSeen = now.Add(-time.Hour)

	// Exactly at the timeout is not yet past it.
	boundary := guiSession("boundary", baseTime)
	boundary.LastSeen = now.Add(-timeout)

	store := testStore(t)
	for _, s := range []Session{fresh, stale, boundary} {
		if err := store.Save(s); err != nil {
			t.Fatalf("Save %s: %v", s.PodID, err)
		}
	}

	idle, err := store.IdleSince(now, timeout)
	if err != nil {
		t.Fatalf("IdleSince: %v", err)
	}
	if len(idle) != 1 {
		t.Fatalf("idle = %d, want 1: %+v", len(idle), idle)
	}
	if idle[0].PodID != "stale" {
		t.Errorf("idle session = %q, want stale", idle[0].PodID)
	}
}

// TestIdleSinceDisabled: idle-timeout 0 turns the reaper off. Reading
// it as "everything is idle" would tear down every live viewer.
func TestIdleSinceDisabled(t *testing.T) {
	store := testStore(t)
	old := guiSession("pod-1", baseTime)
	old.LastSeen = baseTime.Add(-100 * time.Hour)
	if err := store.Save(old); err != nil {
		t.Fatalf("Save: %v", err)
	}

	for _, timeout := range []time.Duration{0, -time.Minute} {
		idle, err := store.IdleSince(baseTime, timeout)
		if err != nil {
			t.Fatalf("IdleSince(%v): %v", timeout, err)
		}
		if len(idle) != 0 {
			t.Errorf("IdleSince(%v) selected %d sessions, want 0",
				timeout, len(idle))
		}
	}
}

func TestSessionStateFileIsPrivate(t *testing.T) {
	store := testStore(t)
	if err := store.Save(guiSession("pod-1", baseTime)); err != nil {
		t.Fatalf("Save: %v", err)
	}
	info, err := os.Stat(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("state file mode = %o, want 600", perm)
	}
}

// TestSaveLeavesNoTempFiles guards the atomic write. On the happy path
// the rename carries the temp file away by itself; the case that needs
// a guard is the one where the rename never happens, because a failed
// save that litters the state dir does it once per retry.
func TestSaveLeavesNoTempFiles(t *testing.T) {
	t.Run("after a successful save", func(t *testing.T) {
		store := testStore(t)
		if err := store.Save(
			guiSession("pod-1", baseTime),
		); err != nil {
			t.Fatalf("Save: %v", err)
		}
		assertOnlyStateFile(t, filepath.Dir(store.Path))
	})

	t.Run("after a failed rename", func(t *testing.T) {
		dir := t.TempDir()
		// A directory at the destination lets the write run all
		// the way to os.Rename and fail there — the one point
		// after the temp file exists. Save would not reach it
		// (its read of the state fails first), so this drives
		// write directly.
		path := filepath.Join(dir, StateFileName)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		store := &SessionStore{Path: path}

		if err := store.write(
			[]Session{guiSession("pod-1", baseTime)},
		); err == nil {
			t.Fatal("write succeeded despite a failed rename")
		}
		assertOnlyStateFile(t, dir)
	})
}

// assertOnlyStateFile fails unless dir holds nothing but the state
// file itself — no temp files left over from a write.
func assertOnlyStateFile(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var leftovers []string
	for _, e := range entries {
		if e.Name() != StateFileName {
			leftovers = append(leftovers, e.Name())
		}
	}
	if len(leftovers) > 0 {
		t.Errorf("state dir holds leftover files %v", leftovers)
	}
}

func TestNewSessionStoreDefaultsToXDGState(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)

	store, err := NewSessionStore("")
	if err != nil {
		t.Fatalf("NewSessionStore: %v", err)
	}
	if store.Path == "" {
		t.Fatal("default store has no path")
	}
	if filepath.Base(store.Path) != StateFileName {
		t.Errorf("path = %q, want it to end in %s",
			store.Path, StateFileName)
	}
	if err := store.Save(guiSession("pod-1", baseTime)); err != nil {
		t.Fatalf("Save to the default path: %v", err)
	}
	if _, err := store.Get("pod-1"); err != nil {
		t.Errorf("Get from the default path: %v", err)
	}
}

func TestNewSessionStoreHonoursExplicitPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "sessions.json")
	store, err := NewSessionStore(path)
	if err != nil {
		t.Fatalf("NewSessionStore: %v", err)
	}
	if store.Path != path {
		t.Fatalf("Path = %q, want %q", store.Path, path)
	}
	if err := store.Save(guiSession("pod-1", baseTime)); err != nil {
		t.Fatalf("Save creates the parent dir: %v", err)
	}
}

func TestNewSessionIDIsUniquePerStart(t *testing.T) {
	a := NewSessionID("pod-1", baseTime)
	b := NewSessionID("pod-1", baseTime.Add(time.Nanosecond))
	c := NewSessionID("pod-2", baseTime)

	if a == b {
		t.Errorf("same id %q for two start times", a)
	}
	if a == c {
		t.Errorf("same id %q for two pods", a)
	}
}

func TestFreeLocalPort(t *testing.T) {
	if got, err := FreeLocalPort(16080); err != nil || got != 16080 {
		t.Errorf("FreeLocalPort(16080) = %d, %v; want 16080, nil",
			got, err)
	}

	got, err := FreeLocalPort(0)
	if err != nil {
		t.Fatalf("FreeLocalPort(0): %v", err)
	}
	if got <= 0 || got > 65535 {
		t.Errorf("FreeLocalPort(0) = %d, want a usable port", got)
	}
}

func TestSessionViewURL(t *testing.T) {
	tests := []struct {
		name string
		sess Session
		want string
	}{
		{
			"gui with a port",
			Session{Mode: ModeGUI, LocalPort: 16080},
			"http://localhost:16080/vnc.html",
		},
		{
			"terminal has no url",
			Session{Mode: ModeTerminal, LocalPort: 16080},
			"",
		},
		{
			"gui without a port",
			Session{Mode: ModeGUI},
			"",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.sess.ViewURL(); got != tt.want {
				t.Errorf("ViewURL = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSessionIdleFor(t *testing.T) {
	s := Session{LastSeen: baseTime}
	if got := s.IdleFor(baseTime.Add(90 * time.Second)); got !=
		90*time.Second {
		t.Errorf("IdleFor = %v, want 90s", got)
	}
}
