package computeruse

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakeIdleStore serves a fixed session set and records deletions, so a
// reap test asserts on what the reaper decided rather than on any
// file the store would otherwise write.
type fakeIdleStore struct {
	sessions []Session
	// idleErr fails the idle lookup.
	idleErr error
	// delErr fails every delete.
	delErr error
	// deleted names the pods whose records were cleared, in order.
	deleted []string
	// gotTimeout records the timeout IdleSince was asked for.
	gotTimeout time.Duration
	// gotNow records the clock IdleSince was measured against.
	gotNow time.Time
}

func (f *fakeIdleStore) IdleSince(
	now time.Time, timeout time.Duration,
) ([]Session, error) {
	f.gotNow = now
	f.gotTimeout = timeout
	if f.idleErr != nil {
		return nil, f.idleErr
	}
	if timeout <= 0 {
		// Mirrors the real store: "off" selects nothing.
		return nil, nil
	}
	var idle []Session
	for _, s := range f.sessions {
		if s.IdleFor(now) > timeout {
			idle = append(idle, s)
		}
	}
	return idle, nil
}

func (f *fakeIdleStore) Delete(podID string) error {
	if f.delErr != nil {
		return f.delErr
	}
	f.deleted = append(f.deleted, podID)
	return nil
}

func reapSession(name string, lastSeen time.Time) Session {
	return Session{
		ID:        "ses_" + name,
		PodID:     name + "-id",
		PodName:   name,
		Mode:      ModeGUI,
		LocalPort: 6080,
		StartedAt: lastSeen.Add(-time.Hour),
		LastSeen:  lastSeen,
	}
}

// fixedNow pins the reaper's clock so idle accounting is exact rather
// than racing the wall clock.
func fixedNow(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

// The whole point: a session past the timeout is torn down and its
// record cleared (US-0123 scenario 3).
func TestReapTearsDownIdleSession(t *testing.T) {
	now := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	store := &fakeIdleStore{
		sessions: []Session{
			reapSession("stale", now.Add(-2*time.Hour)),
		},
	}
	var torn []string
	r := &Reaper{
		Store: store,
		Teardown: func(_ context.Context, s Session) error {
			torn = append(torn, s.PodName)
			return nil
		},
		Now: fixedNow(now),
	}

	res, err := r.Reap(context.Background(), 30*time.Minute)
	if err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if len(torn) != 1 || torn[0] != "stale" {
		t.Fatalf("tore down %v, want [stale]", torn)
	}
	if len(res.Reaped) != 1 || res.Reaped[0] != "stale" {
		t.Fatalf("reaped = %v, want [stale]", res.Reaped)
	}
	if len(store.deleted) != 1 || store.deleted[0] != "stale-id" {
		t.Fatalf("deleted = %v, want [stale-id]", store.deleted)
	}
	if store.gotTimeout != 30*time.Minute {
		t.Errorf("timeout = %v, want 30m", store.gotTimeout)
	}
	if !store.gotNow.Equal(now) {
		t.Errorf("now = %v, want %v", store.gotNow, now)
	}
}

// A session inside the timeout is left alone. This is the property the
// reuse heartbeat depends on: `Touch` moves LastSeen forward, and a
// touched session must be untouchable by the sweep.
func TestReapLeavesLiveSessionAlone(t *testing.T) {
	now := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	store := &fakeIdleStore{
		sessions: []Session{
			reapSession("live", now.Add(-time.Minute)),
		},
	}
	var torn []string
	r := &Reaper{
		Store: store,
		Teardown: func(_ context.Context, s Session) error {
			torn = append(torn, s.PodName)
			return nil
		},
		Now: fixedNow(now),
	}

	res, err := r.Reap(context.Background(), 30*time.Minute)
	if err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if len(torn) != 0 {
		t.Fatalf("reaped a live session: %v", torn)
	}
	if len(res.Reaped) != 0 {
		t.Fatalf("reaped = %v, want none", res.Reaped)
	}
	if len(store.deleted) != 0 {
		t.Fatalf("cleared a live session's record: %v", store.deleted)
	}
}

// A non-positive timeout is the documented "off" value. Treating it as
// "everything is idle" would turn the config into an instruction to
// tear down every live viewer.
func TestReapDisabledByNonPositiveTimeout(t *testing.T) {
	now := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	for _, timeout := range []time.Duration{0, -time.Minute} {
		store := &fakeIdleStore{
			sessions: []Session{
				reapSession("ancient", now.Add(-100*time.Hour)),
			},
		}
		var torn []string
		r := &Reaper{
			Store: store,
			Teardown: func(_ context.Context, s Session) error {
				torn = append(torn, s.PodName)
				return nil
			},
			Now: fixedNow(now),
		}

		res, err := r.Reap(context.Background(), timeout)
		if err != nil {
			t.Fatalf("Reap(%v): %v", timeout, err)
		}
		if len(torn) != 0 || len(res.Reaped) != 0 {
			t.Errorf("timeout %v reaped %v/%v, want nothing",
				timeout, torn, res.Reaped)
		}
	}
}

// An unreachable pod keeps its record: a later sweep must get another
// chance rather than orphaning a stack nothing can see any more.
func TestReapSkipKeepsRecord(t *testing.T) {
	now := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	store := &fakeIdleStore{
		sessions: []Session{
			reapSession("gone", now.Add(-2*time.Hour)),
		},
	}
	r := &Reaper{
		Store: store,
		Teardown: func(context.Context, Session) error {
			return fmt.Errorf("%w: pod not found", ErrSkipReap)
		},
		Now: fixedNow(now),
	}

	res, err := r.Reap(context.Background(), time.Minute)
	if err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if len(store.deleted) != 0 {
		t.Fatalf("a skipped session lost its record: %v", store.deleted)
	}
	if len(res.Skipped) != 1 || res.Skipped[0] != "gone" {
		t.Fatalf("skipped = %v, want [gone]", res.Skipped)
	}
	if len(res.Reaped) != 0 {
		t.Errorf("reaped = %v, want none", res.Reaped)
	}
	if len(res.Errs) != 0 {
		t.Errorf("a skip was reported as an error: %v", res.Errs)
	}
}

// A teardown that genuinely failed is reported and keeps its record —
// dropping it would hide a stack that is still running.
func TestReapTeardownFailureKeepsRecordAndReports(t *testing.T) {
	now := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	store := &fakeIdleStore{
		sessions: []Session{
			reapSession("broken", now.Add(-2*time.Hour)),
		},
	}
	r := &Reaper{
		Store: store,
		Teardown: func(context.Context, Session) error {
			return errors.New("ssh: connection refused")
		},
		Now: fixedNow(now),
	}

	res, err := r.Reap(context.Background(), time.Minute)
	if err != nil {
		t.Fatalf("Reap returned the per-pod failure as its own: %v", err)
	}
	if len(store.deleted) != 0 {
		t.Fatalf("a failed teardown cleared the record: %v", store.deleted)
	}
	if len(res.Errs) != 1 {
		t.Fatalf("errs = %v, want one", res.Errs)
	}
	if !strings.Contains(res.Errs[0].Error(), "connection refused") {
		t.Errorf("error lost the cause: %v", res.Errs[0])
	}
	if !strings.Contains(res.Errs[0].Error(), "broken") {
		t.Errorf("error does not name the pod: %v", res.Errs[0])
	}
	if len(res.Reaped) != 0 {
		t.Errorf("reaped = %v despite the failure", res.Reaped)
	}
}

// One failing pod must not stop the sweep reaching the next.
func TestReapContinuesPastAFailure(t *testing.T) {
	now := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	store := &fakeIdleStore{
		sessions: []Session{
			reapSession("first", now.Add(-2*time.Hour)),
			reapSession("second", now.Add(-3*time.Hour)),
		},
	}
	r := &Reaper{
		Store: store,
		Teardown: func(_ context.Context, s Session) error {
			if s.PodName == "first" {
				return errors.New("boom")
			}
			return nil
		},
		Now: fixedNow(now),
	}

	res, err := r.Reap(context.Background(), time.Minute)
	if err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if len(res.Reaped) != 1 || res.Reaped[0] != "second" {
		t.Fatalf("reaped = %v, want [second]", res.Reaped)
	}
	if len(res.Errs) != 1 {
		t.Fatalf("errs = %v, want one", res.Errs)
	}
}

// The idle lookup failing is the sweep failing: there is no set to act
// on, so it is the caller's to report rather than a per-pod note.
func TestReapPropagatesStoreFailure(t *testing.T) {
	r := &Reaper{
		Store:    &fakeIdleStore{idleErr: errors.New("state file corrupt")},
		Teardown: func(context.Context, Session) error { return nil },
	}
	if _, err := r.Reap(context.Background(), time.Minute); err == nil {
		t.Fatal("Reap hid a failing store")
	}
}

// A reaper with no store or no teardown is a wiring bug, and must say
// so rather than silently sweeping nothing.
func TestReapUnconfiguredErrors(t *testing.T) {
	cases := map[string]*Reaper{
		"no store": {
			Teardown: func(context.Context, Session) error { return nil },
		},
		"no teardown": {Store: &fakeIdleStore{}},
		"nil reaper":  nil,
	}
	for name, r := range cases {
		if _, err := r.Reap(context.Background(), time.Minute); err == nil {
			t.Errorf("%s: Reap succeeded on an unconfigured reaper", name)
		}
	}
}

// A reap emits the stopped event with the idle_timeout reason, which
// is what tells a consumer why a viewer it was watching went away.
func TestReapPublishesIdleTimeoutStopped(t *testing.T) {
	now := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	sess := reapSession("stale", now.Add(-2*time.Hour))
	pub := &reapPublisher{}
	r := &Reaper{
		Store:     &fakeIdleStore{sessions: []Session{sess}},
		Teardown:  func(context.Context, Session) error { return nil },
		Publisher: pub,
		Now:       fixedNow(now),
	}

	if _, err := r.Reap(context.Background(), time.Minute); err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if len(pub.topics) != 1 || pub.topics[0] != TopicStopped {
		t.Fatalf("topics = %v, want [%s]", pub.topics, TopicStopped)
	}
	ev, ok := pub.payloads[0].(StoppedEvent)
	if !ok {
		t.Fatalf("payload = %T, want StoppedEvent", pub.payloads[0])
	}
	if ev.Reason != ReasonIdleTimeout {
		t.Errorf("reason = %q, want %q", ev.Reason, ReasonIdleTimeout)
	}
	if ev.SessionID != sess.ID {
		t.Errorf("session = %q, want %q", ev.SessionID, sess.ID)
	}
}

// A skipped or failed session must not announce a teardown that did
// not happen.
func TestReapPublishesNothingWhenTeardownDidNotHappen(t *testing.T) {
	now := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	for name, teardownErr := range map[string]error{
		"skipped": fmt.Errorf("%w: unreachable", ErrSkipReap),
		"failed":  errors.New("boom"),
	} {
		pub := &reapPublisher{}
		r := &Reaper{
			Store: &fakeIdleStore{
				sessions: []Session{
					reapSession("stale", now.Add(-2*time.Hour)),
				},
			},
			Teardown: func(context.Context, Session) error {
				return teardownErr
			},
			Publisher: pub,
			Now:       fixedNow(now),
		}
		if _, err := r.Reap(context.Background(), time.Minute); err != nil {
			t.Fatalf("%s: Reap: %v", name, err)
		}
		if len(pub.topics) != 0 {
			t.Errorf("%s: published %v for a teardown that did not "+
				"happen", name, pub.topics)
		}
	}
}

// A record that would not clear is reported, and the pod is not
// counted as reaped: the next sweep has to see it again.
func TestReapDeleteFailureIsReported(t *testing.T) {
	now := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	store := &fakeIdleStore{
		sessions: []Session{
			reapSession("stale", now.Add(-2*time.Hour)),
		},
		delErr: errors.New("state file read-only"),
	}
	r := &Reaper{
		Store:    store,
		Teardown: func(context.Context, Session) error { return nil },
		Now:      fixedNow(now),
	}

	res, err := r.Reap(context.Background(), time.Minute)
	if err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if len(res.Reaped) != 0 {
		t.Errorf("reaped = %v despite a failed record clear", res.Reaped)
	}
	if len(res.Errs) != 1 {
		t.Fatalf("errs = %v, want one", res.Errs)
	}
}

// reapPublisher records published events.
type reapPublisher struct {
	topics   []string
	payloads []any
}

func (p *reapPublisher) Publish(
	_ context.Context, topic string, payload any,
) error {
	p.topics = append(p.topics, topic)
	p.payloads = append(p.payloads, payload)
	return nil
}
