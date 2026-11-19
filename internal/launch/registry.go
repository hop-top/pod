package launch

import (
	"fmt"
	"sort"
)

// Registry holds known tool configurations keyed by name.
type Registry struct {
	tools map[string]ToolConfig
}

// NewRegistry returns a registry populated with built-in tools.
func NewRegistry() *Registry {
	r := &Registry{tools: make(map[string]ToolConfig)}
	r.registerBuiltins()
	return r
}

// Get returns the config for a tool, or an error listing
// known tools if the name is unrecognized.
func (r *Registry) Get(name string) (ToolConfig, error) {
	tc, ok := r.tools[name]
	if !ok {
		return ToolConfig{}, fmt.Errorf(
			"unknown tool %q; known tools: %s",
			name, r.knownNames(),
		)
	}
	return tc, nil
}

// List returns all registered tool configs sorted by name.
func (r *Registry) List() []ToolConfig {
	out := make([]ToolConfig, 0, len(r.tools))
	for _, tc := range r.tools {
		out = append(out, tc)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

// Register adds or overrides a tool config.
func (r *Registry) Register(tc ToolConfig) {
	r.tools[tc.Name] = tc
}

func (r *Registry) knownNames() string {
	names := make([]string, 0, len(r.tools))
	for n := range r.tools {
		names = append(names, n)
	}
	sort.Strings(names)
	out := ""
	for i, n := range names {
		if i > 0 {
			out += ", "
		}
		out += n
	}
	return out
}

func (r *Registry) registerBuiltins() {
	// Local agents — port-forward + env + spawn.
	agents := []ToolConfig{
		{
			Name:    "claude",
			Type:    LocalAgent,
			Harness: true,
			Binary:  "claude",
			Ports:   []int{8741},
			EnvVars: map[string]string{
				"OPENAI_BASE_URL": "http://localhost:{{port}}/v1",
				"OPENAI_API_KEY":  "{{api_key}}",
			},
		},
		{
			Name:    "codex",
			Type:    LocalAgent,
			Harness: true,
			Binary:  "codex",
			Ports:   []int{8741},
			EnvVars: map[string]string{
				"OPENAI_BASE_URL": "http://localhost:{{port}}/v1",
				"OPENAI_API_KEY":  "{{api_key}}",
			},
		},
		{
			Name:    "aider",
			Type:    LocalAgent,
			Harness: true,
			Binary:  "aider",
			DefaultArgs: []string{
				"--openai-api-base",
				"http://localhost:{{port}}/v1",
			},
			Ports: []int{8741},
			EnvVars: map[string]string{
				"OPENAI_API_KEY": "{{api_key}}",
			},
		},
		{
			Name:    "opencode",
			Type:    LocalAgent,
			Harness: true,
			Binary:  "opencode",
			Ports:   []int{8741},
			EnvVars: map[string]string{
				"OPENAI_BASE_URL": "http://localhost:{{port}}/v1",
				"OPENAI_API_KEY":  "{{api_key}}",
			},
		},
		{
			Name:    "pi",
			Type:    LocalAgent,
			Harness: true,
			Binary:  "pi",
			Ports:   []int{8741},
			EnvVars: map[string]string{
				"OPENAI_BASE_URL": "http://localhost:{{port}}/v1",
				"OPENAI_API_KEY":  "{{api_key}}",
			},
		},
		{
			Name:   "ibr",
			Type:   LocalAgent,
			Binary: "ibr",
			Ports:  []int{8741},
			EnvVars: map[string]string{
				"OPENAI_BASE_URL": "http://localhost:{{port}}/v1",
				"OPENAI_API_KEY":  "{{api_key}}",
			},
		},
	}

	// Remote IDEs — SSH config + remote server + open.
	ides := []ToolConfig{
		{
			Name:   "vscode",
			Type:   RemoteIDE,
			Binary: "code",
			DefaultArgs: []string{
				"--remote",
				"ssh-remote+pod-{{pod}}",
			},
		},
		{
			Name:   "cursor",
			Type:   RemoteIDE,
			Binary: "cursor",
			DefaultArgs: []string{
				"--remote",
				"ssh-remote+pod-{{pod}}",
			},
		},
		{
			Name:   "jetbrains",
			Type:   RemoteIDE,
			Binary: "jetbrains-gateway",
			DefaultArgs: []string{
				"ssh", "pod-{{pod}}",
			},
		},
		{
			Name:   "zed",
			Type:   RemoteIDE,
			Binary: "zed",
			DefaultArgs: []string{
				"ssh://pod-{{pod}}",
			},
		},
	}

	// Viewers — watch a running pod, drive nothing on it. The
	// binary is the platform browser opener rather than a fixed
	// name, so it is resolved at launch, not catalogued here.
	viewers := []ToolConfig{
		{
			Name:   ViewerToolName,
			Type:   Viewer,
			Binary: "browser",
		},
	}

	for _, tc := range agents {
		r.tools[tc.Name] = tc
	}
	for _, tc := range ides {
		r.tools[tc.Name] = tc
	}
	for _, tc := range viewers {
		r.tools[tc.Name] = tc
	}
}
