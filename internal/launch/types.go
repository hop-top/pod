package launch

// ToolType classifies how a tool connects to a pod.
type ToolType int

const (
	// RemoteIDE connects via SSH and opens a remote editor.
	RemoteIDE ToolType = iota
	// LocalAgent port-forwards then spawns a local process.
	LocalAgent
	// Viewer watches a pod's display or terminal read-only. It
	// spawns nothing on the pod: the GUI view opens a browser on
	// an already-forwarded local port and the terminal view
	// attaches a read-only tmux client (ADR-014).
	Viewer
)

var toolTypeNames = [...]string{
	"remote-ide",
	"local-agent",
	"viewer",
}

func (t ToolType) String() string {
	if int(t) >= 0 && int(t) < len(toolTypeNames) {
		return toolTypeNames[t]
	}
	return "unknown"
}

// ToolConfig describes how to launch a specific dev tool.
type ToolConfig struct {
	Name        string
	Type        ToolType
	Binary      string
	DefaultArgs []string
	Ports       []int
	EnvVars     map[string]string // template placeholders
	// Harness marks an agent harness (claude, codex, ...) that
	// runs on the pod by default and locally only under --local.
	// A LocalAgent without it (ibr) always runs locally.
	Harness bool
}

// LaunchOptions captures user intent for a launch command.
type LaunchOptions struct {
	Tool      string
	PodName   string // explicit or resolved
	ModelName string
	DryRun    bool
	ExtraArgs []string // passthrough after --
	Viewer    ViewerOptions
	// Local runs a harness on this machine (port forward + env +
	// local spawn) instead of on the pod.
	Local bool
	// Runtime forces the pod-side runtime by name. Empty falls
	// back to Service.DefaultRuntime, then auto-selection.
	Runtime string
	// Attach connects the user's terminal to the harness session
	// after it starts. False prints how to attach instead.
	Attach bool
}

// Report describes a pod-side launch. It is the --format json
// document of `pod launch <harness>`.
type Report struct {
	Pod      string   `json:"pod"`
	Tool     string   `json:"tool"`
	Runtime  string   `json:"runtime"`
	Session  string   `json:"session"`
	Reused   bool     `json:"reused"`
	Attached bool     `json:"attached"`
	Attach   string   `json:"attach"`
	View     string   `json:"view"`
	DryRun   bool     `json:"dry_run"`
	Steps    []string `json:"steps,omitempty"`
	// Type, Model and ExtraArgs are set on the dry-run plan of a
	// non-harness tool (viewer, remote IDE, local agent).
	Type      string   `json:"type,omitempty"`
	Model     string   `json:"model,omitempty"`
	ExtraArgs []string `json:"extra_args,omitempty"`
}

// ViewerOptions carries the viewer-only flags. They are inert for
// every other tool type.
type ViewerOptions struct {
	// Terminal selects the read-only tmux attach instead of the
	// browser view. It needs no display stack (US-0122 scenario 3).
	Terminal bool
	// NoOpen prints the view URL rather than opening a browser.
	NoOpen bool
}

// AgentOptions captures user intent for the agent command.
type AgentOptions struct {
	ModelName   string
	PodName     string
	ContextPath string
}

// ResolvedTarget holds the resolved pod + model for launch.
type ResolvedTarget struct {
	PodName string
	PodID   string
	ModelID string
	Port    int
	APIKey  string
}
