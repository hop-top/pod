package model

import (
	"path/filepath"
	"strings"
)

// defaultTemplates holds known-good vLLM configurations for
// tested model families.
var defaultTemplates = []ModelTemplate{
	{
		ID:          "qwen-coder-32b",
		Patterns:    []string{"*Qwen*Coder*32B*"},
		Parser:      "hermes",
		ToolCalling: true,
		MinGPUs:     2,
		MinVRAM:     80,
		DefaultCtx:  32768,
		ExtraArgs: []string{
			"--enable-auto-tool-choice",
			"--tool-call-parser", "hermes",
		},
	},
	{
		ID:          "qwen-coder-7b",
		Patterns:    []string{"*Qwen*Coder*7B*"},
		Parser:      "hermes",
		ToolCalling: true,
		MinGPUs:     1,
		MinVRAM:     24,
		DefaultCtx:  32768,
		ExtraArgs: []string{
			"--enable-auto-tool-choice",
			"--tool-call-parser", "hermes",
		},
	},
	{
		ID:          "glm-4.5-9b",
		Patterns:    []string{"*GLM*9B*"},
		ToolCalling: false,
		MinGPUs:     1,
		MinVRAM:     24,
		DefaultCtx:  8192,
	},
	{
		ID:          "deepseek-v3",
		Patterns:    []string{"*DeepSeek*V3*"},
		ToolCalling: false,
		MinGPUs:     8,
		MinVRAM:     640,
		DefaultCtx:  16384,
	},
}

// genericTemplate is the fallback for unrecognized models.
var genericTemplate = ModelTemplate{
	ID:         "generic",
	MinGPUs:    1,
	MinVRAM:    24,
	DefaultCtx: 4096,
}

// ModelRegistry resolves model IDs to known templates.
type ModelRegistry struct {
	templates []ModelTemplate
}

// NewRegistry creates a registry with built-in templates.
func NewRegistry() *ModelRegistry {
	return &ModelRegistry{templates: defaultTemplates}
}

// NewRegistryWith creates a registry with custom templates.
func NewRegistryWith(templates []ModelTemplate) *ModelRegistry {
	return &ModelRegistry{templates: templates}
}

// Resolve finds the best-matching template for a model ID.
// Returns the generic template and matched=false when no
// pattern matches.
func (r *ModelRegistry) Resolve(modelID string) (
	tmpl ModelTemplate, matched bool,
) {
	upper := strings.ToUpper(modelID)
	for _, t := range r.templates {
		for _, pattern := range t.Patterns {
			if globMatch(strings.ToUpper(pattern), upper) {
				return t, true
			}
		}
	}
	return genericTemplate, false
}

// Templates returns all registered templates.
func (r *ModelRegistry) Templates() []ModelTemplate {
	out := make([]ModelTemplate, len(r.templates))
	copy(out, r.templates)
	return out
}

// globMatch performs case-insensitive glob matching. Uses
// filepath.Match on a slash-normalized name so that `*`
// can match across path separators in model IDs like
// "Qwen/Qwen2.5-Coder-32B-Instruct".
func globMatch(pattern, name string) bool {
	// Replace slashes so filepath.Match `*` works across
	// the entire model ID string.
	norm := func(s string) string {
		return strings.ReplaceAll(s, "/", "-")
	}
	ok, _ := filepath.Match(norm(pattern), norm(name))
	return ok
}
