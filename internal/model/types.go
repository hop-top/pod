package model

import (
	"fmt"
	"time"
)

// ModelStatus represents the lifecycle state of a model instance.
type ModelStatus int

const (
	StatusStarting ModelStatus = iota
	StatusReady
	StatusError
	StatusStopped
)

var statusNames = [...]string{
	"starting",
	"ready",
	"error",
	"stopped",
}

func (s ModelStatus) String() string {
	if int(s) >= 0 && int(s) < len(statusNames) {
		return statusNames[s]
	}
	return fmt.Sprintf("ModelStatus(%d)", s)
}

// ParseModelStatus converts a string to ModelStatus.
func ParseModelStatus(s string) (ModelStatus, error) {
	for i, name := range statusNames {
		if name == s {
			return ModelStatus(i), nil
		}
	}
	return 0, fmt.Errorf("unknown model status: %q", s)
}

// ModelTemplate holds known-good vLLM configuration for a
// specific model family.
type ModelTemplate struct {
	ID          string   `json:"id" yaml:"id"`
	Patterns    []string `json:"patterns" yaml:"patterns"`
	Parser      string   `json:"parser,omitempty" yaml:"parser,omitempty"`
	ToolCalling bool     `json:"tool_calling" yaml:"tool_calling"`
	MinGPUs     int      `json:"min_gpus" yaml:"min_gpus"`
	MinVRAM     int      `json:"min_vram" yaml:"min_vram"`
	DefaultCtx  int      `json:"default_ctx" yaml:"default_ctx"`
	ExtraArgs   []string `json:"extra_args,omitempty" yaml:"extra_args,omitempty"`
}

// GPURequirement returns a human-readable GPU requirement string.
func (t ModelTemplate) GPURequirement() string {
	return fmt.Sprintf(
		"%d GPU(s) with %d GB VRAM each",
		t.MinGPUs, t.MinVRAM,
	)
}

// ModelInstance represents a deployed vLLM model process.
type ModelInstance struct {
	ID        string      `json:"id"`
	ModelID   string      `json:"model_id"`
	PodName   string      `json:"pod_name"`
	Port      int         `json:"port"`
	MemoryPct int         `json:"memory_pct"`
	GPUs      int         `json:"gpus"`
	Status    ModelStatus `json:"status"`
	PID       int         `json:"pid"`
	APIKey    string      `json:"api_key"`
	StartedAt time.Time   `json:"started_at"`
}

// ServeOpts configures a model serve request.
type ServeOpts struct {
	MemoryPct   int
	ContextSize int
	GPUs        int
	Wait        bool
	ExtraArgs   []string
}

// DefaultServeOpts returns sensible defaults.
func DefaultServeOpts() ServeOpts {
	return ServeOpts{
		MemoryPct: 100,
		Wait:      true,
	}
}
