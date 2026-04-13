package launch

// ToolType classifies how a tool connects to a pod.
type ToolType int

const (
	// RemoteIDE connects via SSH and opens a remote editor.
	RemoteIDE ToolType = iota
	// LocalAgent port-forwards then spawns a local process.
	LocalAgent
)

var toolTypeNames = [...]string{
	"remote-ide",
	"local-agent",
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
}

// AgentOptions captures user intent for the agent command.
type AgentOptions struct {
	ModelName   string
	PodName     string
	ContextPath string
}

// ResolvedTarget holds the resolved pod + model for launch.
type ResolvedTarget struct {
	PodName  string
	PodID    string
	ModelID  string
	Port     int
	APIKey   string
}
