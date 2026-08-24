// Package computeruse provisions the view-only display stack on a
// computer-use pod and tracks the viewer sessions watching it.
//
// A computer-use pod runs TigerVNC's Xvnc — one process carrying both
// the X framebuffer and the VNC server — fronted by noVNC for the
// browser. Agent processes attach to that framebuffer through DISPLAY;
// the owner watches it view-only. Both the VNC port and the noVNC web
// endpoint bind to localhost on the pod, so the only route to the view
// is the managed SSH local forward (ADR-005, ADR-014).
//
// The package has two halves:
//
//   - display.go — remote stack provisioning over SSH: bring up,
//     health-check, tear down. Provisioning is idempotent: a live
//     stack is reused, never duplicated (US-0123).
//   - session.go — local viewer-session state, so `pod show` can
//     report the URL, `pod launch viewer` can reuse a live tunnel,
//     and idle sessions can be reaped. It lives on the user's
//     machine, not the pod, because the tunnel outlives the command
//     that opened it.
package computeruse

import (
	"fmt"
	"net/url"
	"time"
)

// Mode distinguishes the two views onto a pod (ADR-014).
type Mode string

const (
	// ModeGUI is the noVNC browser view over an SSH forward.
	ModeGUI Mode = "gui"
	// ModeTerminal is the read-only tmux attach. It needs no
	// display stack, only tmux over SSH (US-0122 scenario 3).
	ModeTerminal Mode = "terminal"
)

// ParseMode converts a string into a Mode, rejecting anything else.
func ParseMode(s string) (Mode, error) {
	switch Mode(s) {
	case ModeGUI:
		return ModeGUI, nil
	case ModeTerminal:
		return ModeTerminal, nil
	default:
		return "", fmt.Errorf(
			"unknown computer-use mode: %q (want gui or terminal)",
			s)
	}
}

func (m Mode) String() string { return string(m) }

// StopReason explains why a stack or viewer went away. The set is
// closed — see docs/api/events.md.
type StopReason string

const (
	// ReasonPodStopped is teardown that rode along with `pod stop`.
	ReasonPodStopped StopReason = "pod_stopped"
	// ReasonPodDestroyed is teardown that rode along with
	// `pod destroy`.
	ReasonPodDestroyed StopReason = "pod_destroyed"
	// ReasonIdleTimeout is teardown of a viewer that went quiet for
	// longer than computer-use.idle-timeout.
	ReasonIdleTimeout StopReason = "idle_timeout"
)

func (r StopReason) String() string { return string(r) }

// Defaults for the remote stack. Every one of these is overridable
// through StackOptions; they exist so a caller that knows nothing
// beyond "bring up a display" gets a working stack.
const (
	// DefaultDisplay is the X display number Xvnc claims.
	DefaultDisplay = 1
	// DefaultGeometry is the framebuffer size.
	DefaultGeometry = "1280x800"
	// DefaultDepth is the framebuffer colour depth.
	DefaultDepth = 24
	// DefaultWebPort is the pod-local port noVNC listens on.
	DefaultWebPort = 6080
	// VNCBasePort is the port Xvnc binds for display N: 5900+N.
	VNCBasePort = 5900
)

// Stack describes a display stack running on a pod.
type Stack struct {
	// Display is the X display number, e.g. 1 for ":1". Agent
	// processes get DISPLAY=:1 so they draw on this framebuffer.
	Display int `json:"display"`
	// VNCPort is the pod-local RFB port Xvnc listens on
	// (VNCBasePort+Display).
	VNCPort int `json:"vnc_port"`
	// WebPort is the pod-local port noVNC serves the browser
	// client from. Bound to loopback; never published.
	WebPort int `json:"web_port"`
	// Secret is the stack's VNC connection password in plaintext,
	// empty when the pod is running a stack that predates it.
	Secret string `json:"secret,omitempty"`
	// Reused reports that provisioning found this stack already
	// running and left it alone (US-0123 scenario 2).
	Reused bool `json:"reused"`
}

// DisplayEnv returns the DISPLAY value agent processes launched on the
// pod must carry to draw on this stack's framebuffer.
func (s Stack) DisplayEnv() string {
	return fmt.Sprintf(":%d", s.Display)
}

// Session is one viewer watching a pod, persisted locally so a later
// command can report it, reuse its tunnel, or reap it when idle.
type Session struct {
	ID         string `json:"id"`
	PodID      string `json:"pod_id"`
	PodName    string `json:"pod_name"`
	Mode       Mode   `json:"mode"`
	LocalPort  int    `json:"local_port"`
	RemotePort int    `json:"remote_port"`
	Display    int    `json:"display"`
	// ForwardPID is the local process carrying the forward, or 0
	// when the transport's forward is not an addressable process.
	// It is recorded because the forward outlives the `pod start`
	// that opened it: a later `pod stop` has nothing else to kill.
	ForwardPID int `json:"forward_pid,omitempty"`
	// MachineID names the machine that opened this forward. A
	// session's port and pid are meaningful only there, so a reader
	// elsewhere may report it but must not act on it.
	MachineID string `json:"machine_id,omitempty"`
	// Secret is the stack's VNC password, carried so ViewURL can
	// open the viewer without prompting. Local scratch on the
	// owner's own machine, mode-600 like the rest of the record.
	Secret    string    `json:"secret,omitempty"`
	StartedAt time.Time `json:"started_at"`
	LastSeen  time.Time `json:"last_seen"`
}

// ViewURL returns the local noVNC URL for a GUI session, or "" for a
// terminal session, which has no URL to open.
//
// When the session carries the stack's secret the URL autoconnects and
// hands noVNC the password itself, so opening it lands straight on the
// framebuffer. Xvnc offers only VncAuth: without this the owner meets
// a prompt for a password that exists nowhere they can read it.
//
// The secret rides in the FRAGMENT, never the query string. A fragment
// is not sent to the server, so it stays out of request logs and
// Referer headers while noVNC still reads it.
func (s Session) ViewURL() string {
	if s.Mode != ModeGUI || s.LocalPort == 0 {
		return ""
	}
	base := fmt.Sprintf("http://localhost:%d/vnc.html", s.LocalPort)
	if s.Secret == "" {
		return base
	}
	return fmt.Sprintf("%s?autoconnect=true#password=%s",
		base, url.QueryEscape(s.Secret))
}

// IdleFor reports how long the session has gone without a heartbeat,
// measured against now.
func (s Session) IdleFor(now time.Time) time.Duration {
	return now.Sub(s.LastSeen)
}
