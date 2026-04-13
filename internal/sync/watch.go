package sync

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"
	"hop.top/pod/internal/domain"
)

// Watcher watches for filesystem events. Abstracted for
// testability; production code uses fsnotify.
type Watcher interface {
	// Events returns a channel that receives file paths
	// when they change.
	Events() <-chan string

	// Errors returns a channel for watcher errors.
	Errors() <-chan error

	// Add registers a path for recursive watching.
	Add(path string) error

	// Close stops watching.
	Close() error
}

// Watch monitors local for changes and incrementally
// pushes to remote with debouncing.
func (s *RsyncService) Watch(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
	local, remote string,
	opts WatchOptions,
) error {
	return s.WatchWith(
		ctx, pod, conn, local, remote, opts, nil,
	)
}

// WatchWith is like Watch but accepts an explicit Watcher
// for testing. When w is nil, a real fsnotify watcher is
// created.
func (s *RsyncService) WatchWith(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
	local, remote string,
	opts WatchOptions,
	w Watcher,
) error {
	debounce := opts.Debounce
	if debounce == 0 {
		debounce = DefaultDebounce
	}

	if w == nil {
		fw, err := newFSNotifyWatcher(local)
		if err != nil {
			return fmt.Errorf("watch setup: %w", err)
		}
		w = fw
	}
	defer w.Close()

	// Initial full sync.
	if _, err := s.Push(
		ctx, pod, conn, local, remote, opts.Options,
	); err != nil {
		return fmt.Errorf("initial sync: %w", err)
	}

	timer := time.NewTimer(debounce)
	if !timer.Stop() {
		<-timer.C
	}
	pending := false

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()

		case _, ok := <-w.Events():
			if !ok {
				return nil
			}
			if !pending {
				timer.Reset(debounce)
				pending = true
			}

		case err, ok := <-w.Errors():
			if !ok {
				return nil
			}
			log.Printf("[watch] error: %v", err)

		case <-timer.C:
			pending = false
			st, err := s.Push(
				ctx, pod, conn,
				local, remote, opts.Options,
			)
			if err != nil {
				log.Printf("[watch] sync error: %v", err)
				continue
			}
			log.Printf(
				"[watch] synced %d files (%d bytes) in %s",
				st.Files, st.Bytes, st.Elapsed,
			)
		}
	}
}

// fsNotifyWatcher wraps fsnotify for production use.
// Kept in this file; a stub build-tag could replace it
// for environments without fsnotify.
type fsNotifyWatcher struct {
	events chan string
	errors chan error
	done   chan struct{}
	inner  *fsnotify.Watcher
}

func newFSNotifyWatcher(
	path string,
) (*fsNotifyWatcher, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf(
			"fsnotify new: %w", err,
		)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		w.Close()
		return nil, fmt.Errorf(
			"resolve path: %w", err,
		)
	}
	if err := w.Add(abs); err != nil {
		w.Close()
		return nil, fmt.Errorf(
			"watch add %s: %w", abs, err,
		)
	}

	fw := &fsNotifyWatcher{
		events: make(chan string, 64),
		errors: make(chan error, 8),
		done:   make(chan struct{}),
		inner:  w,
	}

	go fw.loop()
	return fw, nil
}

func (f *fsNotifyWatcher) Events() <-chan string {
	return f.events
}

func (f *fsNotifyWatcher) Errors() <-chan error {
	return f.errors
}

func (f *fsNotifyWatcher) Add(path string) error {
	return f.inner.Add(path)
}

func (f *fsNotifyWatcher) Close() error {
	close(f.done)
	return f.inner.Close()
}

func (f *fsNotifyWatcher) loop() {
	for {
		select {
		case <-f.done:
			return
		case ev, ok := <-f.inner.Events:
			if !ok {
				return
			}
			f.events <- ev.Name
		case err, ok := <-f.inner.Errors:
			if !ok {
				return
			}
			f.errors <- err
		}
	}
}
