package sync_test

import (
	"context"
	"testing"
	"time"

	"hop.top/pod/internal/ssh/sshtest"
	psync "hop.top/pod/internal/sync"
)

// fakeWatcher implements sync.Watcher for testing.
type fakeWatcher struct {
	events chan string
	errors chan error
}

func newFakeWatcher() *fakeWatcher {
	return &fakeWatcher{
		events: make(chan string, 10),
		errors: make(chan error, 10),
	}
}

func (w *fakeWatcher) Events() <-chan string {
	return w.events
}

func (w *fakeWatcher) Errors() <-chan error {
	return w.errors
}

func (w *fakeWatcher) Add(path string) error {
	return nil
}

func (w *fakeWatcher) Close() error {
	return nil
}

func TestWatch_DebounceAndSync(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	// mkdir + rsync both succeed
	runner.RunOutput["ssh"] = nil
	runner.RunOutput["rsync"] = []byte(rsyncStatsOutput)

	svc := psync.NewRsyncService(runner)
	w := newFakeWatcher()

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	done := make(chan error, 1)
	go func() {
		done <- svc.WatchWith(
			ctx, testPod(), testConn(),
			"./data", "/workspace/data",
			psync.WatchOptions{
				Debounce: 50 * time.Millisecond,
			},
			w,
		)
	}()

	// Wait for initial sync (Push) to run.
	time.Sleep(100 * time.Millisecond)

	// Fire multiple rapid events — should coalesce.
	w.events <- "file1.py"
	w.events <- "file2.py"
	w.events <- "file3.py"

	// Wait for debounce + sync.
	time.Sleep(200 * time.Millisecond)

	cancel()
	err := <-done
	if err != nil && err != context.Canceled {
		t.Fatalf("Watch: %v", err)
	}

	// Should have: initial push + one debounced push.
	// Each push = 1 ssh (mkdir) + 1 rsync = 2 calls.
	// Total = 4 calls minimum.
	rsyncCalls := 0
	for _, c := range runner.Calls {
		if c.Name == "rsync" {
			rsyncCalls++
		}
	}
	if rsyncCalls < 2 {
		t.Errorf(
			"rsync calls = %d; want >= 2 (initial + debounced)",
			rsyncCalls,
		)
	}
}

func TestWatch_CancelStops(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	runner.RunOutput["ssh"] = nil
	runner.RunOutput["rsync"] = []byte(rsyncStatsOutput)

	svc := psync.NewRsyncService(runner)
	w := newFakeWatcher()

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	done := make(chan error, 1)
	go func() {
		done <- svc.WatchWith(
			ctx, testPod(), testConn(),
			"./data", "/workspace/data",
			psync.WatchOptions{
				Debounce: 50 * time.Millisecond,
			},
			w,
		)
	}()

	// Let initial sync complete.
	time.Sleep(100 * time.Millisecond)
	cancel()

	err := <-done
	if err != nil && err != context.Canceled {
		t.Fatalf("expected context.Canceled, got: %v", err)
	}
}
