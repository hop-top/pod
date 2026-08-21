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
}

// LaunchOptions captures user intent for a launch command.
type LaunchOptions struct {
	Tool      string
	PodName   string // explicit or resolved
	ModelName string
	DryRun    bool
	ExtraArgs []string // passthrough after --
	Viewer    ViewerOptions
}

// ViewerOptions carries the viewer-only flags. They are inert for
// every other tool type.
type ViewerOptions struct {
	// Terminal selects the read-only tmux attach instead of the
	// browser view. It needs no display stack (US-0122 scenario 3).
	Terminal bool
	// NoOpen prints the view URL rather than opening a browser.
	NoOpen bool
	// Port overrides the local forwarded port. Zero defers to the
	// configured computer-use.port, and zero there means auto.
	Port int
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
