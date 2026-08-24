package computeruse

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

// ErrNoForwardPID reports that a forward cannot be addressed by pid.
var ErrNoForwardPID = errors.New(
	"computer-use: forward has no process id")

// ForwardProcess is the optional half of a forward that runs as a
// local process. The docker and daytona adapters shell out to socat,
// so their closer knows a pid; an in-process forward does not.
//
// It is optional for the same reason PortForwarder is: an adapter
// that cannot answer must not be forced to invent one.
type ForwardProcess interface {
	// ForwardPID is the local process carrying the forward, or 0
	// when there is none to address.
	ForwardPID() int
}

// ForwardPID reports the pid behind a forward, or 0 when the forward
// does not run as an addressable local process.
//
// Zero is the fail-closed answer: KillForward refuses it, so a
// forward that cannot say what it is never becomes a signal aimed at
// something else.
func ForwardPID(c io.Closer) int {
	if c == nil {
		return 0
	}
	fp, ok := c.(ForwardProcess)
	if !ok {
		return 0
	}
	pid := fp.ForwardPID()
	if pid < 0 {
		return 0
	}
	return pid
}

// KillForward stops a forward left behind by an earlier command.
//
// A forward opened by `pod start` outlives that process: it is a
// child of a CLI invocation that has already exited, so the operating
// system reparents it rather than reaping it, and it goes on holding
// the local port after the pod it pointed at is gone. The recorded
// pid is what a later `pod stop` has to work with.
//
// Non-positive pids are refused rather than passed through: 0 and -1
// address the caller's own process group and every process it owns,
// so a missing pid must never reach a kill.
func KillForward(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("%w: refusing to signal pid %d",
			ErrNoForwardPID, pid)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf(
			"computer-use: find forward process %d: %w", pid, err)
	}
	// An already-dead forward is the desired state, not a failure:
	// stop is called on pods whose start process died long ago.
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		if errors.Is(err, os.ErrProcessDone) {
			return nil
		}
		return fmt.Errorf(
			"computer-use: stop forward process %d: %w", pid, err)
	}
	return nil
}
