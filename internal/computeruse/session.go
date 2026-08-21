package computeruse

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"time"

	"hop.top/kit/go/core/xdg"
)

// ErrNoSession reports that no viewer session is recorded for a pod.
// Callers distinguish it with errors.Is; it is not a failure on the
// paths that merely ask whether a session exists.
var ErrNoSession = errors.New("computer-use: no viewer session")

// StateFileName is the JSON file viewer sessions live in, under the
// pod XDG state dir.
const StateFileName = "computer-use-sessions.json"

// SessionStore persists viewer sessions on the user's machine.
//
// The state is a single JSON file, not a SQLite table, and the
// difference is deliberate. Pods are domain data — they outlive the
// machine, carry a schema worth migrating, and are queried by fields
// worth indexing, so internal/domain earns its store. Viewer sessions
// are none of that: they are per-machine scratch describing tunnels
// that belong to this laptop and die with it. There is one session per
// pod for a single user (ADR-012), so every query is a full scan of a
// handful of records, and the whole file is worth reading and
// rewriting on any change.
//
// What the state does have to do is survive process exit — the SSH
// forward outlives the command that opened it — and that a plain file
// does as well as a database. It also stays inspectable and
// deletable by hand, which matters for state whose failure mode is a
// stale record pointing at a tunnel that is already gone.
type SessionStore struct {
	// Path is the JSON file backing the store. Empty means the
	// default XDG location, resolved on first use.
	Path string
}

// NewSessionStore returns a store backed by the given file. An empty
// path resolves to the pod XDG state dir, honouring XDG_STATE_HOME so
// tests and isolated environments redirect without touching real
// state.
func NewSessionStore(path string) (*SessionStore, error) {
	if path == "" {
		dir, err := xdg.StateDir("pod")
		if err != nil {
			return nil, fmt.Errorf(
				"computer-use: state dir: %w", err)
		}
		path = filepath.Join(dir, StateFileName)
	}
	return &SessionStore{Path: path}, nil
}

// Save writes a session, replacing any existing record for the same
// pod. One pod carries at most one viewer session: a second viewer on
// the same pod reuses the first one's tunnel rather than opening a
// competing forward (US-0123 scenario 2).
func (s *SessionStore) Save(sess Session) error {
	if sess.ID == "" {
		return fmt.Errorf("computer-use: session has no id")
	}
	if sess.PodID == "" {
		return fmt.Errorf(
			"computer-use: session %q has no pod id", sess.ID)
	}
	return s.mutate(func(all []Session) []Session {
		for i := range all {
			if all[i].PodID == sess.PodID {
				all[i] = sess
				return all
			}
		}
		return append(all, sess)
	})
}

// Get returns the session recorded for a pod, or ErrNoSession.
func (s *SessionStore) Get(podID string) (Session, error) {
	all, err := s.List()
	if err != nil {
		return Session{}, err
	}
	for _, sess := range all {
		if sess.PodID == podID {
			return sess, nil
		}
	}
	return Session{}, fmt.Errorf(
		"%w for pod %q", ErrNoSession, podID)
}

// List returns every recorded session, ordered by start time so
// output is stable across calls. A missing state file is an empty
// list, not an error: no viewer has ever run on this machine.
func (s *SessionStore) List() ([]Session, error) {
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf(
			"computer-use: read session state: %w", err)
	}
	if len(data) == 0 {
		return nil, nil
	}

	var all []Session
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf(
			"computer-use: parse session state %s: %w",
			s.Path, err)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].StartedAt.Equal(all[j].StartedAt) {
			return all[i].ID < all[j].ID
		}
		return all[i].StartedAt.Before(all[j].StartedAt)
	})
	return all, nil
}

// Delete drops the session for a pod. Deleting a pod with no session
// is not an error — teardown must converge on "nothing recorded"
// whether or not anything was.
func (s *SessionStore) Delete(podID string) error {
	return s.mutate(func(all []Session) []Session {
		kept := all[:0]
		for _, sess := range all {
			if sess.PodID != podID {
				kept = append(kept, sess)
			}
		}
		return kept
	})
}

// Touch records a heartbeat at now for the pod's session, which is
// what keeps it out of IdleSince's reach. Returns ErrNoSession when
// there is nothing to touch.
func (s *SessionStore) Touch(podID string, now time.Time) error {
	found := false
	err := s.mutate(func(all []Session) []Session {
		for i := range all {
			if all[i].PodID == podID {
				all[i].LastSeen = now
				found = true
			}
		}
		return all
	})
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w for pod %q", ErrNoSession, podID)
	}
	return nil
}

// IdleSince returns the sessions whose last heartbeat is older than
// timeout as measured from now — the set an idle reaper tears down
// (US-0123 scenario 3).
//
// A non-positive timeout disables the reaper and selects nothing.
// Treating it as "everything is idle" would turn the documented
// "0 means off" config value into an instruction to tear down every
// live viewer.
func (s *SessionStore) IdleSince(
	now time.Time, timeout time.Duration,
) ([]Session, error) {
	if timeout <= 0 {
		return nil, nil
	}
	all, err := s.List()
	if err != nil {
		return nil, err
	}
	var idle []Session
	for _, sess := range all {
		if sess.IdleFor(now) > timeout {
			idle = append(idle, sess)
		}
	}
	return idle, nil
}

// mutate applies fn to the stored set and writes the result back.
func (s *SessionStore) mutate(fn func([]Session) []Session) error {
	all, err := s.List()
	if err != nil {
		return err
	}
	return s.write(fn(all))
}

// write persists the session set, replacing the file atomically so a
// crash mid-write cannot leave truncated JSON behind — an unreadable
// state file would strand every recorded tunnel at once.
func (s *SessionStore) write(all []Session) error {
	if all == nil {
		all = []Session{}
	}
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return fmt.Errorf(
			"computer-use: encode session state: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf(
			"computer-use: create state dir: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".sessions-*.json")
	if err != nil {
		return fmt.Errorf(
			"computer-use: create temp state: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf(
			"computer-use: write session state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf(
			"computer-use: close session state: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return fmt.Errorf(
			"computer-use: chmod session state: %w", err)
	}
	if err := os.Rename(tmpName, s.Path); err != nil {
		return fmt.Errorf(
			"computer-use: replace session state: %w", err)
	}
	return nil
}

// NewSessionID returns an identifier for a viewer session, shaped like
// the `ses_` ids in docs/api/sessions.md.
func NewSessionID(podID string, startedAt time.Time) string {
	return fmt.Sprintf("ses_%s_%d", podID, startedAt.UnixNano())
}

// FreeLocalPort returns the configured local port, or an
// operating-system-assigned free one when configured is 0.
//
// Binding to :0 and reading back the port is the only way to learn a
// free one; the socket is closed immediately, so this is a hint and
// not a reservation. The caller opens the forward next, which is soon
// enough that the race is theoretical.
func FreeLocalPort(configured int) (int, error) {
	if configured > 0 {
		return configured, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf(
			"computer-use: pick local port: %w", err)
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf(
			"computer-use: pick local port: unexpected addr %T",
			ln.Addr())
	}
	return addr.Port, nil
}
