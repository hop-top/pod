// Package runtime is the seam for "where on the pod the harness
// process runs".
//
// A harness (claude, codex, opencode, aider, pi) started by
// `pod launch` executes on the pod, inside one Runtime. The Runtime
// owns the isolation boundary (the pod host itself, a devvm VM, a
// devcontainer) and the session that holds the process; pod owns
// the transport (domain.Connector, usually SSH) and the
// terminal attach.
//
// # Extension point
//
// A new runtime is ONE new file in this package that implements
// Runtime and registers itself:
//
//	func init() { Register(devvm{}) }
//
// Nothing else changes: selection ([Select]) discovers it by name,
// `--runtime <name>` and `launch.runtime` address it, and the
// launcher treats every Session the same way. A runtime sits on the
// pod, so everything it does goes through the domain.Connector it
// is handed; it never opens its own network path and never moves
// credentials (harness login happens on the pod through the
// harness's own flow).
//
// Files a new runtime MUST NOT edit: runtime.go, registry.go,
// select.go, host.go, shell.go, and anything under internal/launch
// or internal/cli. Tests go in the runtime's own *_test.go; use
// runtimetest.Conn for a scripted Connector.
//
// Contract:
//
//   - Name is the stable, lowercase identifier.
//   - Available is a cheap read-only probe. It reports false plus a
//     one-line reason; it never errors and never mutates the pod.
//   - Prepare checks the harness binary exists INSIDE the runtime
//     (returning [ErrBinaryMissing]-shaped errors, never installing),
//     starts the session detached when absent, and reuses a live one.
//     It returns the commands that attach to it.
//   - Session.AttachCmd and ViewCmd run on the POD HOST over SSH with
//     a tty. A runtime whose process lives deeper (a VM, a container)
//     wraps its hop inside that command string.
//   - Stop ends the session; it is a no-op when already gone.
package runtime

import (
	"context"

	"hop.top/pod/internal/domain"
)

// Spec describes the harness process to run.
type Spec struct {
	// Pod is the pod name.
	Pod string
	// Tool is the harness name (claude, codex, ...).
	Tool string
	// Binary is the executable looked up inside the runtime.
	Binary string
	// Args are passed to Binary.
	Args []string
	// Env is extra, non-secret environment for the process.
	Env map[string]string
	// Workdir is the start directory inside the runtime; empty
	// means the runtime default.
	Workdir string
	// Session names the tmux session. Build it with SessionName.
	Session string
}

// Session is a running (or reused) harness session.
type Session struct {
	// Runtime is the Name of the runtime that holds it.
	Runtime string `json:"runtime"`
	// Name is the session name.
	Name string `json:"session"`
	// Reused reports a live session was found and not restarted.
	Reused bool `json:"reused"`
	// AttachCmd attaches interactively. Run on the pod host with
	// a tty.
	AttachCmd string `json:"attach_cmd"`
	// ViewCmd attaches read-only (ADR-014 view-only). Run on the
	// pod host with a tty.
	ViewCmd string `json:"view_cmd"`
}

// ToolFilter is an OPTIONAL interface a Runtime implements when it
// cannot host every harness (a VM image that ships only some tools).
// [Select] consults it: auto-selection skips the runtime with the
// reason, a forced `--runtime` fails with it. A Runtime that does not
// implement ToolFilter supports every tool.
type ToolFilter interface {
	// Supports reports whether the runtime can host tool; false
	// carries a one-line reason. It is read-only.
	Supports(tool string) (ok bool, reason string)
}

// Runtime is one place on the pod where a harness can run.
type Runtime interface {
	// Name is the stable identifier (host, devvm, devcontainer).
	Name() string
	// Available probes whether the runtime can run here. It is
	// read-only; false carries a one-line reason.
	Available(
		ctx context.Context,
		conn domain.Connector,
		pod *domain.Pod,
	) (ok bool, reason string)
	// Prepare ensures the session exists and returns how to
	// attach to it.
	Prepare(
		ctx context.Context,
		conn domain.Connector,
		spec Spec,
	) (Session, error)
	// Stop ends the session. No-op when it is already gone.
	Stop(
		ctx context.Context,
		conn domain.Connector,
		sess Session,
	) error
}
