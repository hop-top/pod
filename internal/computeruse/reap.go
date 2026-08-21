package computeruse

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Pod has no daemon, so nothing wakes up on a timer to notice that a
// viewer has gone quiet. The reaper is therefore opportunistic: a pod
// verb that is already doing computer-use work sweeps the recorded
// sessions on its way past, and the sweep is what enforces
// computer-use.idle-timeout (US-0123 scenario 3).
//
// Two properties make that safe to hang off a verb.
//
// It never reaps what is in use. `Touch` records a heartbeat on every
// reuse, so a session that was just re-attached is by definition not
// idle; IdleSince measures against that heartbeat and a non-positive
// timeout selects nothing at all.
//
// It never decides the verb's fate. Every teardown failure is collected
// and reported, never returned as the verb's error: a stale viewer that
// would not tear down must not stop a pod from starting.

// IdleStore is the slice of SessionStore a reaper needs: find the
// sessions that went quiet, and forget the ones it tore down.
type IdleStore interface {
	IdleSince(now time.Time, timeout time.Duration) ([]Session, error)
	Delete(podID string) error
}

// SessionTeardown tears the display stack down for one idle session.
// It is the seam between the reaper — which only knows sessions — and
// whatever can actually reach a pod, which the cli layer owns.
//
// Returning ErrSkipReap tells the reaper the session could not be
// reached and its record must be left alone, so a later sweep tries
// again rather than orphaning a stack the user can no longer see.
type SessionTeardown func(ctx context.Context, sess Session) error

// ErrSkipReap reports that an idle session could not be torn down now
// and must keep its record for a later sweep.
var ErrSkipReap = errors.New("computer-use: session not reapable now")

// ReapResult reports one sweep.
type ReapResult struct {
	// Reaped names the pods whose stacks were torn down as idle.
	Reaped []string
	// Skipped names the pods that were idle but unreachable, whose
	// records were kept for a later sweep.
	Skipped []string
	// Errs collects teardown failures, one per pod that failed.
	Errs []error
}

// Reaper tears down viewer sessions idle past a timeout.
type Reaper struct {
	// Store holds the recorded sessions. Required.
	Store IdleStore
	// Teardown stops one session's stack. Required.
	Teardown SessionTeardown
	// Publisher receives pod.computer-use.stopped for each reap. Nil
	// is supported; Publish absorbs it.
	Publisher Publisher
	// Now supplies the clock. Nil means time.Now().UTC().
	Now func() time.Time
}

// Reap tears down every session idle longer than timeout.
//
// A non-positive timeout is the documented "off" value and sweeps
// nothing — IdleSince already refuses to treat it as "everything is
// idle", and Reap inherits that rather than restating it.
func (r *Reaper) Reap(
	ctx context.Context, timeout time.Duration,
) (ReapResult, error) {
	var res ReapResult
	if r == nil || r.Store == nil || r.Teardown == nil {
		return res, fmt.Errorf("computer-use: reaper not configured")
	}

	now := r.now()
	idle, err := r.Store.IdleSince(now, timeout)
	if err != nil {
		return res, err
	}

	for _, sess := range idle {
		err := r.Teardown(ctx, sess)
		switch {
		case err == nil:
			// The record goes only after the stack did. A record
			// dropped ahead of a failed teardown would hide a
			// stack nothing can reach any more.
			if delErr := r.Store.Delete(sess.PodID); delErr != nil {
				res.Errs = append(res.Errs, fmt.Errorf(
					"computer-use: clear session for pod %q: %w",
					sess.PodName, delErr))
				continue
			}
			res.Reaped = append(res.Reaped, sess.PodName)
			_ = Publish(
				ctx, r.Publisher, TopicStopped,
				StoppedPayload(sess, ReasonIdleTimeout, now),
			)
		case errors.Is(err, ErrSkipReap):
			res.Skipped = append(res.Skipped, sess.PodName)
		default:
			res.Errs = append(res.Errs, fmt.Errorf(
				"computer-use: reap idle session for pod %q: %w",
				sess.PodName, err))
		}
	}
	return res, nil
}

func (r *Reaper) now() time.Time {
	if r.Now == nil {
		return time.Now().UTC()
	}
	return r.Now()
}
