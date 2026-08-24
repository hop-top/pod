package model

import "testing"

func TestRegistry_ResolveKnownModels(t *testing.T) {
	reg := NewRegistry()

	tests := []struct {
		modelID   string
		wantID    string
		wantMatch bool
	}{
		{
			"Qwen/Qwen2.5-Coder-32B-Instruct",
			"qwen-coder-32b", true,
		},
		{
			"Qwen/Qwen2.5-Coder-7B-Instruct",
			"qwen-coder-7b", true,
		},
		{
			"THUDM/GLM-4.5-9B-Chat",
			"glm-4.5-9b", true,
		},
		{
			"deepseek-ai/DeepSeek-V3",
			"deepseek-v3", true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.modelID, func(t *testing.T) {
			tmpl, matched := reg.Resolve(tt.modelID)
			if matched != tt.wantMatch {
				t.Errorf("matched = %v, want %v",
					matched, tt.wantMatch)
			}
			if tmpl.ID != tt.wantID {
				t.Errorf("ID = %q, want %q",
					tmpl.ID, tt.wantID)
			}
		})
	}
}

func TestRegistry_ResolveUnknownModel(t *testing.T) {
	reg := NewRegistry()
	tmpl, matched := reg.Resolve("some/unknown-model")
	if matched {
		t.Error("unknown model should not match")
	}
	if tmpl.ID != "generic" {
		t.Errorf("ID = %q, want %q", tmpl.ID, "generic")
	}
}

func TestRegistry_Templates(t *testing.T) {
	reg := NewRegistry()
	tmpls := reg.Templates()
	if len(tmpls) != 4 {
		t.Errorf("Templates() len = %d, want 4", len(tmpls))
	}
}

func TestRegistry_CustomTemplates(t *testing.T) {
	custom := []ModelTemplate{
		{ID: "custom", Patterns: []string{"*Custom*"}},
	}
	reg := NewRegistryWith(custom)
	tmpl, matched := reg.Resolve("MyCustomModel")
	if !matched {
		t.Error("custom pattern should match")
	}
	if tmpl.ID != "custom" {
		t.Errorf("ID = %q, want %q", tmpl.ID, "custom")
	}
}
