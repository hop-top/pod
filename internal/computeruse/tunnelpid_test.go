package computeruse

import (
	"errors"
	"io"
	"testing"
)

// pidCloser is a forward that knows its own process, the shape the
// docker and daytona adapters hand back.
type pidCloser struct{ pid int }

func (pidCloser) Close() error      { return nil }
func (p pidCloser) ForwardPID() int { return p.pid }

// plainCloser is a forward that does not, e.g. an in-process one.
type plainCloser struct{}

func (plainCloser) Close() error { return nil }

// TestForwardPIDReadsAProcessBackedForward pins the reason this
// exists: a session that records the pid can kill the forward from a
// LATER command, which is the whole difference between a tunnel that
// dies with the pod and one that orphans to PID 1.
func TestForwardPIDReadsAProcessBackedForward(t *testing.T) {
	if got := ForwardPID(pidCloser{pid: 4242}); got != 4242 {
		t.Errorf("ForwardPID = %d; want 4242", got)
	}
}

// TestForwardPIDIsZeroWhenUnknown keeps it fail-closed: a forward
// that cannot report a pid reports 0, and 0 must never be killed.
func TestForwardPIDIsZeroWhenUnknown(t *testing.T) {
	if got := ForwardPID(plainCloser{}); got != 0 {
		t.Errorf("ForwardPID(plain) = %d; want 0", got)
	}
	if got := ForwardPID(nil); got != 0 {
		t.Errorf("ForwardPID(nil) = %d; want 0", got)
	}
}

// TestKillForwardRefusesNonPositivePIDs is the guard that matters: 0
// and negative pids address process groups or every process the user
// owns, so they must be refused rather than passed to a kill.
func TestKillForwardRefusesNonPositivePIDs(t *testing.T) {
	for _, pid := range []int{0, -1} {
		if err := KillForward(pid); !errors.Is(err, ErrNoForwardPID) {
			t.Errorf("KillForward(%d) = %v; want ErrNoForwardPID",
				pid, err)
		}
	}
}

var _ io.Closer = pidCloser{}
