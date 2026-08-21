package computeruse

import (
	"os"
	"strings"
	"sync"
)

// machineID is resolved once: the hostname does not change under a
// running command, and every session written by one invocation must
// carry the same stamp.
var machineID = sync.OnceValue(resolveMachineID)

// MachineID names the machine a viewer session belongs to.
//
// A session records a local port and a forward pid, and both are
// facts about one machine only: a pid from this laptop names an
// unrelated process on another, and the port describes a forward that
// exists nowhere else. Stamping the machine is what lets a reader
// tell a record it may act on from one it may only report.
//
// The hostname is enough for that. It is not a security boundary and
// is not meant to be unique across the world — only to distinguish
// the handful of machines one person uses.
func MachineID() string { return machineID() }

func resolveMachineID() string {
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		// A machine that cannot name itself still needs a stamp;
		// "unknown" groups those together rather than leaving the
		// field empty, which would read as a legacy record.
		return "unknown"
	}
	return strings.Join(strings.Fields(name), "-")
}

// IsLocal reports whether this session was recorded by the machine
// reading it.
//
// Only a local session may be acted on: its pid and port name
// processes and ports here. A remote one is still worth listing —
// "you have a viewer open on your other laptop" is useful — but
// killing its pid here would signal an unrelated process.
//
// A session with no MachineID predates stamping and is treated as
// local, which is what it was when it was written.
func (s Session) IsLocal() bool {
	return s.MachineID == "" || s.MachineID == MachineID()
}
